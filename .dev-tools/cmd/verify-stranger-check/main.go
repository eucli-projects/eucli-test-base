package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"eucli-test-base-devtools/common/toolutil"
)

const (
	maxScanFileBytes  = 4 * 1024 * 1024
	binaryProbeBytes  = 8192
	strangerAtomLabel = "verify-stranger-check"
)

var (
	ignoredDirs = map[string]bool{
		".git": true, "node_modules": true, "target": true, "dist": true,
		"dist-app": true, "dist-ssr": true, "build": true, "vendor": true,
		".cache": true, ".tmp": true, ".venv": true, ".pnpm": true,
		".vite": true, ".vite-temp": true, ".vitest-cache": true,
		".dart_tool": true, ".worktrees": true, "management": true,
		"testdata": true, "__tests__": true,
	}
	binaryExts = map[string]bool{
		".exe": true, ".dll": true, ".so": true, ".dylib": true, ".pdb": true,
		".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
		".ico": true, ".bmp": true, ".zip": true, ".tar": true, ".gz": true,
		".tgz": true, ".7z": true, ".rar": true, ".pdf": true, ".woff": true,
		".woff2": true, ".ttf": true, ".otf": true, ".eot": true, ".db": true,
		".sqlite": true, ".sqlite3": true, ".wasm": true, ".bin": true,
	}

	winDrivePathRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9_:/\\])([A-Za-z]:(?:\\{1,2}|/)[A-Za-z0-9._~\-\p{Han}]+)`)
	unixHomePathRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.])(/(?:Users|home)/[A-Za-z0-9._-]+(?:/[^\s"'` + "`" + `)\],;]*)?)`)
	uncRawPathRe   = regexp.MustCompile(`(?:^|[\s"'` + "`" + `(=,;])(\\\\[A-Za-z0-9][A-Za-z0-9._-]{1,62}\\[A-Za-z0-9._$-]+)`)
	uncEscPathRe   = regexp.MustCompile(`(?:^|[\s"'` + "`" + `(=,;])(\\\\\\\\[A-Za-z0-9][A-Za-z0-9._-]{1,62}\\\\[A-Za-z0-9._$-]+)`)
	ipv4WordRe     = regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`)
)

type stringListFlag []string

func (s *stringListFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringListFlag) Set(val string) error {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return errors.New("forbidden token 不能为空")
	}
	*s = append(*s, trimmed)
	return nil
}

type strangerOptions struct {
	root         string
	forbidTokens []string
	forbidFile   string
	asJSON       bool
}

type forbidTokenEntry struct {
	raw   string
	lower string
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	opts, exitCode, done := parseFlags(args, stdout, stderr)
	if done {
		return exitCode
	}

	absRoot, err := toolutil.CanonicalPath(opts.root)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[%s] %v\n", strangerAtomLabel, err)
		return 2
	}

	tokens, err := collectForbidTokens(opts.forbidTokens, opts.forbidFile)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[%s] %v\n", strangerAtomLabel, err)
		return 2
	}

	findings, err := scanWorkspace(absRoot, tokens)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[%s] 扫描工作区失败: %v\n", strangerAtomLabel, err)
		return 1
	}

	sortFindings(findings)
	emitReport(findings, opts.asJSON, stdout, stderr)
	if len(findings) > 0 {
		return 1
	}
	return 0
}

func parseFlags(args []string, stdout, stderr io.Writer) (strangerOptions, int, bool) {
	fs := flag.NewFlagSet(strangerAtomLabel, flag.ContinueOnError)
	fs.SetOutput(stderr)

	var opts strangerOptions
	var tokens stringListFlag
	fs.StringVar(&opts.root, "root", ".", "目标仓库根目录")
	fs.Var(&tokens, "forbid-token", "禁止出现的仓库私有上下文标记（可重复传入，大小写不敏感）")
	fs.StringVar(&opts.forbidFile, "forbid-file", "", "可选禁用词清单文件路径（每行一条，支持 # 注释）")
	fs.BoolVar(&opts.asJSON, "json", false, "以结构化 JSON 输出复核结果")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stdout, "用法: %s [--root <DIR>] [--forbid-token <T>]... [--forbid-file <PATH>] [--json]\n\n陌生人视角复核原子：扫描公开源码、配置、清单、脚本与 Markdown 文档，拦截宿主机绝对路径、私有内网 IP 与私有上下文泄漏。\n", strangerAtomLabel)
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return strangerOptions{}, 0, true
		}
		return strangerOptions{}, 2, true
	}
	opts.forbidTokens = []string(tokens)
	return opts, 0, false
}

func collectForbidTokens(cliTokens []string, filePath string) ([]forbidTokenEntry, error) {
	seen := make(map[string]bool)
	var out []forbidTokenEntry
	add := func(tok string) {
		trimmed := strings.TrimSpace(tok)
		if trimmed == "" {
			return
		}
		lower := strings.ToLower(trimmed)
		if seen[lower] {
			return
		}
		seen[lower] = true
		out = append(out, forbidTokenEntry{raw: trimmed, lower: lower})
	}

	for _, t := range cliTokens {
		add(t)
	}
	if strings.TrimSpace(filePath) != "" {
		raw, err := os.ReadFile(filePath)
		if err != nil {
			return nil, fmt.Errorf("无法读取 --forbid-file %q: %w", filePath, err)
		}
		for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			add(trimmed)
		}
	}
	return out, nil
}

func scanWorkspace(absRoot string, tokens []forbidTokenEntry) ([]toolutil.Finding, error) {
	var findings []toolutil.Finding
	err := filepath.WalkDir(absRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if p != absRoot && ignoredDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if shouldSkipFile(d) {
			return nil
		}
		rel, rerr := filepath.Rel(absRoot, p)
		if rerr != nil {
			return rerr
		}
		fileFindings, ferr := scanSingleFile(p, filepath.ToSlash(rel), tokens)
		if ferr != nil {
			return ferr
		}
		findings = append(findings, fileFindings...)
		return nil
	})
	return findings, err
}

func shouldSkipFile(d fs.DirEntry) bool {
	name := d.Name()
	lower := strings.ToLower(name)
	if binaryExts[strings.ToLower(filepath.Ext(lower))] {
		return true
	}
	if isTestFilename(lower) {
		return true
	}
	info, err := d.Info()
	if err != nil || !info.Mode().IsRegular() {
		return true
	}
	return info.Size() == 0 || info.Size() > maxScanFileBytes
}

func isTestFilename(lower string) bool {
	if strings.HasSuffix(lower, "_test.go") || strings.HasSuffix(lower, "_test.py") || strings.HasSuffix(lower, "_test.rs") {
		return true
	}
	if strings.HasPrefix(lower, "test_") && strings.HasSuffix(lower, ".py") {
		return true
	}
	return strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec.")
}

func scanSingleFile(absPath, relSlash string, tokens []forbidTokenEntry) ([]toolutil.Finding, error) {
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return nil, err
	}
	if isBinaryPayload(raw) {
		return nil, nil
	}

	var findings []toolutil.Finding
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	for idx, line := range lines {
		lineNo := idx + 1
		findings = append(findings, inspectLine(relSlash, lineNo, line, tokens)...)
	}
	return findings, nil
}

func isBinaryPayload(raw []byte) bool {
	probeLen := len(raw)
	if probeLen > binaryProbeBytes {
		probeLen = binaryProbeBytes
	}
	return bytes.IndexByte(raw[:probeLen], 0) >= 0
}

func inspectLine(relSlash string, lineNo int, line string, tokens []forbidTokenEntry) []toolutil.Finding {
	var findings []toolutil.Finding

	if m := winDrivePathRe.FindStringSubmatch(line); m != nil {
		findings = append(findings, toolutil.Finding{
			RuleID:  "STRANGER-01",
			File:    relSlash,
			Line:    lineNo,
			Message: "检测到硬编码 Windows 盘符绝对路径: " + m[1],
			FixHint: "替换为相对路径、环境变量占位符（如 %APPDATA%、<工作目录>）或命令行入参",
		})
	}
	if hit := findUnixHomeOrUNC(line); hit != "" {
		findings = append(findings, toolutil.Finding{
			RuleID:  "STRANGER-02",
			File:    relSlash,
			Line:    lineNo,
			Message: "检测到硬编码用户主目录或 UNC 共享绝对路径: " + hit,
			FixHint: "替换为中性占位符（如 ~/.config、<工作目录>）或外部配置参数",
		})
	}
	if ip := findPrivateRFC1918IP(line); ip != "" {
		findings = append(findings, toolutil.Finding{
			RuleID:  "STRANGER-03",
			File:    relSlash,
			Line:    lineNo,
			Message: "检测到硬编码私网 RFC1918 IPv4 地址: " + ip,
			FixHint: "默认配置与示例仅允许回环地址（127.0.0.1 / localhost），内网目标须由运行时配置注入",
		})
	}
	if len(tokens) > 0 {
		findings = append(findings, checkForbiddenTokens(relSlash, lineNo, line, tokens)...)
	}
	return findings
}

func findUnixHomeOrUNC(line string) string {
	if m := unixHomePathRe.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	if m := uncRawPathRe.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	if m := uncEscPathRe.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	return ""
}

func findPrivateRFC1918IP(line string) string {
	for _, loc := range ipv4WordRe.FindAllStringIndex(line, -1) {
		if loc[0] > 0 {
			prev := line[loc[0]-1]
			if prev == '.' || prev == 'v' || prev == 'V' {
				continue
			}
		}
		if loc[1] < len(line) && line[loc[1]] == '.' {
			continue
		}
		cand := line[loc[0]:loc[1]]
		addr, err := netip.ParseAddr(cand)
		if err != nil || !addr.Is4() {
			continue
		}
		if isRFC1918(addr.As4()) {
			return cand
		}
	}
	return ""
}

func isRFC1918(octets [4]byte) bool {
	if octets[0] == 10 {
		return true
	}
	if octets[0] == 172 && octets[1] >= 16 && octets[1] <= 31 {
		return true
	}
	return octets[0] == 192 && octets[1] == 168
}

func checkForbiddenTokens(relSlash string, lineNo int, line string, tokens []forbidTokenEntry) []toolutil.Finding {
	lowerLine := strings.ToLower(line)
	var findings []toolutil.Finding
	for _, tok := range tokens {
		if strings.Contains(lowerLine, tok.lower) {
			findings = append(findings, toolutil.Finding{
				RuleID:  "STRANGER-04",
				File:    relSlash,
				Line:    lineNo,
				Message: "命中受禁私有上下文词条: " + tok.raw,
				FixHint: "改用完全自包含的公开表述，剥离作者私有工程或内部环境依赖",
			})
		}
	}
	return findings
}

func sortFindings(findings []toolutil.Finding) {
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].RuleID != findings[j].RuleID {
			return findings[i].RuleID < findings[j].RuleID
		}
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].Message < findings[j].Message
	})
}

func emitReport(findings []toolutil.Finding, asJSON bool, stdout, stderr io.Writer) {
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"passed":   len(findings) == 0,
			"count":    len(findings),
			"findings": findings,
		})
		return
	}
	if len(findings) == 0 {
		_, _ = fmt.Fprintf(stdout, "[%s] PASS (0 findings)\n", strangerAtomLabel)
		return
	}
	for _, f := range findings {
		_, _ = fmt.Fprintf(stderr, "%s\n", f.String())
	}
	_, _ = fmt.Fprintf(stderr, "[%s] FAIL (%d findings)\n", strangerAtomLabel, len(findings))
}
