package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"eucli-test-base-devtools/common/toolutil"
)

type rustCacheStep struct {
	workspaces string
	sharedKey  string
	key        string
	line       int
}

type goSetupStep struct {
	cacheDisabled bool
	depPath       string
	line          int
}

type nodeSetupStep struct {
	cache string
	job   string
	line  int
}

type workflowCacheSummary struct {
	rel             string
	hasRustTool     bool
	rustCaches      []rustCacheStep
	goSetups        []goSetupStep
	nodeSetups      []nodeSetupStep
	nodeInstallJobs map[string]bool
}

func checkWorkflowCacheParity(wfDir string) []toolutil.Finding {
	ciRaw, err := os.ReadFile(filepath.Join(wfDir, "ci.yml"))
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(wfDir)
	if err != nil {
		return nil
	}
	ciSummary := parseWorkflowCacheSummary(".github/workflows/ci.yml", normalizeLF(string(ciRaw)))

	var findings []toolutil.Finding
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "release") || (!strings.HasSuffix(name, ".yml") && !strings.HasSuffix(name, ".yaml")) {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(wfDir, name))
		if rerr != nil {
			continue
		}
		relSummary := parseWorkflowCacheSummary(".github/workflows/"+name, normalizeLF(string(raw)))
		findings = append(findings, compareRustCacheParity(ciSummary, relSummary)...)
		findings = append(findings, compareGoCacheParity(ciSummary, relSummary)...)
		findings = append(findings, compareNodeCacheParity(ciSummary, relSummary)...)
	}
	return findings
}

func normalizeLF(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

func parseWorkflowCacheSummary(rel, txt string) workflowCacheSummary {
	sum := workflowCacheSummary{
		rel:             rel,
		nodeInstallJobs: map[string]bool{},
	}
	lines := strings.Split(txt, "\n")
	inJobs := false
	currentJob := ""
	for i := 0; i < len(lines); i++ {
		clean := stripYAMLComment(lines[i])
		if clean == "" {
			continue
		}
		indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " "))
		if indent == 0 {
			inJobs = clean == "jobs:"
			currentJob = ""
			continue
		}
		if inJobs && indent == 2 {
			if k, _, ok := strings.Cut(clean, ":"); ok {
				currentJob = unquoteYAML(k)
			}
			continue
		}
		if lineRunsNodeInstall(clean) {
			sum.nodeInstallJobs[currentJob] = true
		}
		usesVal, ok := parseUsesDirective(clean)
		if !ok {
			continue
		}
		collectActionCacheStep(&sum, lines, i, usesVal, currentJob)
	}
	return sum
}

func collectActionCacheStep(sum *workflowCacheSummary, lines []string, idx int, usesVal, currentJob string) {
	switch {
	case strings.HasPrefix(usesVal, "dtolnay/rust-toolchain"),
		strings.HasPrefix(usesVal, "actions-rust-lang/setup-rust-toolchain"):
		sum.hasRustTool = true
	case strings.HasPrefix(usesVal, "Swatinem/rust-cache"):
		withMap := parseStepWithBlock(lines, idx)
		sum.rustCaches = append(sum.rustCaches, rustCacheStep{
			workspaces: normalizeWorkspaces(withMap["workspaces"]),
			sharedKey:  withMap["shared-key"],
			key:        withMap["key"],
			line:       idx + 1,
		})
	case strings.HasPrefix(usesVal, "actions/setup-go"):
		withMap := parseStepWithBlock(lines, idx)
		sum.goSetups = append(sum.goSetups, goSetupStep{
			cacheDisabled: strings.EqualFold(withMap["cache"], "false"),
			depPath:       withMap["cache-dependency-path"],
			line:          idx + 1,
		})
	case strings.HasPrefix(usesVal, "actions/setup-node"):
		withMap := parseStepWithBlock(lines, idx)
		sum.nodeSetups = append(sum.nodeSetups, nodeSetupStep{
			cache: withMap["cache"],
			job:   currentJob,
			line:  idx + 1,
		})
	}
}

func lineRunsNodeInstall(clean string) bool {
	lower := strings.ToLower(clean)
	return (strings.Contains(lower, "pnpm") && strings.Contains(lower, "install")) || strings.Contains(lower, "npm ci")
}

func parseUsesDirective(clean string) (string, bool) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(clean, "-"))
	k, v, ok := strings.Cut(trimmed, ":")
	if !ok || unquoteYAML(k) != "uses" {
		return "", false
	}
	return unquoteYAML(v), true
}

func parseStepWithBlock(lines []string, usesIdx int) map[string]string {
	out := map[string]string{}
	usesLine := lines[usesIdx]
	usesIndent := len(usesLine) - len(strings.TrimLeft(usesLine, " "))
	if strings.HasPrefix(strings.TrimLeft(usesLine, " "), "-") {
		usesIndent += 2
	}

	withIdx := findWithBlockStart(lines, usesIdx, usesIndent)
	if withIdx < 0 {
		return out
	}
	withIndent := len(lines[withIdx]) - len(strings.TrimLeft(lines[withIdx], " "))
	for j := withIdx + 1; j < len(lines); j++ {
		clean := stripYAMLComment(lines[j])
		if clean == "" {
			continue
		}
		indent := len(lines[j]) - len(strings.TrimLeft(lines[j], " "))
		if indent <= withIndent {
			break
		}
		k, v, ok := strings.Cut(clean, ":")
		if !ok {
			continue
		}
		key := unquoteYAML(k)
		val := strings.TrimSpace(v)
		if val == "|" || val == ">" || val == "|-" || val == ">-" {
			val, j = readIndentedBlockScalar(lines, j, indent)
		} else {
			val = unquoteYAML(val)
		}
		out[key] = val
	}
	return out
}

func findWithBlockStart(lines []string, usesIdx, usesIndent int) int {
	for j := usesIdx + 1; j < len(lines); j++ {
		clean := stripYAMLComment(lines[j])
		if clean == "" {
			continue
		}
		indent := len(lines[j]) - len(strings.TrimLeft(lines[j], " "))
		if indent < usesIndent || (indent == usesIndent && strings.HasPrefix(clean, "-")) {
			return -1
		}
		if indent == usesIndent && clean == "with:" {
			return j
		}
	}
	return -1
}

func readIndentedBlockScalar(lines []string, startIdx, keyIndent int) (string, int) {
	var parts []string
	lastIdx := startIdx
	for j := startIdx + 1; j < len(lines); j++ {
		raw := lines[j]
		if strings.TrimSpace(raw) == "" {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		if indent <= keyIndent {
			break
		}
		parts = append(parts, strings.TrimSpace(raw))
		lastIdx = j
	}
	return strings.Join(parts, "\n"), lastIdx
}

func normalizeWorkspaces(raw string) string {
	var items []string
	for _, line := range strings.Split(raw, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			items = append(items, t)
		}
	}
	sort.Strings(items)
	return strings.Join(items, "\n")
}

func compareRustCacheParity(ci, rel workflowCacheSummary) []toolutil.Finding {
	if len(ci.rustCaches) == 0 {
		return nil
	}
	if rel.hasRustTool && len(rel.rustCaches) == 0 {
		return []toolutil.Finding{{
			RuleID:  "CI-03",
			File:    rel.rel,
			Message: "发版工作流安装了 Rust 工具链却未配置 Swatinem/rust-cache，无法复用日常 CI 编译缓存",
			FixHint: "在发版工作流中补充 Swatinem/rust-cache@v2 并与 ci.yml 配置一致的 shared-key 与 workspaces",
		}}
	}
	var findings []toolutil.Finding
	for _, rc := range rel.rustCaches {
		if rc.sharedKey == "" {
			findings = append(findings, toolutil.Finding{
				RuleID:  "CI-03",
				File:    rel.rel,
				Line:    rc.line,
				Message: "Swatinem/rust-cache 未设置 shared-key，默认按任务名分桶会导致日常 CI 与发版缓存无法互通",
				FixHint: "在 ci.yml 与 " + rel.rel + " 的 Swatinem/rust-cache 中设置相同的 shared-key",
			})
			continue
		}
		if hasMatchingWorkspace(ci.rustCaches, rc.workspaces) && !hasMatchingRustKey(ci.rustCaches, rc) {
			findings = append(findings, toolutil.Finding{
				RuleID:  "CI-03",
				File:    rel.rel,
				Line:    rc.line,
				Message: "发版工作流 Swatinem/rust-cache 的 shared-key/key 与 ci.yml 同工作区配置不一致，导致缓存无法互通",
				FixHint: "对齐 ci.yml 与 " + rel.rel + " 中同工作区 Swatinem/rust-cache 的 shared-key 与 key（避免给发版加 release- 前缀）",
			})
		}
	}
	return findings
}

func hasMatchingWorkspace(list []rustCacheStep, workspaces string) bool {
	for _, item := range list {
		if item.workspaces == workspaces {
			return true
		}
	}
	return false
}

func hasMatchingRustKey(list []rustCacheStep, target rustCacheStep) bool {
	for _, item := range list {
		if item.workspaces == target.workspaces && item.sharedKey == target.sharedKey && item.key == target.key {
			return true
		}
	}
	return false
}

func compareGoCacheParity(ci, rel workflowCacheSummary) []toolutil.Finding {
	if len(ci.goSetups) == 0 || len(rel.goSetups) == 0 {
		return nil
	}
	ciPaths := map[string]bool{}
	ciAllDisabled := true
	for _, g := range ci.goSetups {
		if !g.cacheDisabled {
			ciAllDisabled = false
			ciPaths[g.depPath] = true
		}
	}
	if ciAllDisabled {
		return nil
	}
	var findings []toolutil.Finding
	for _, g := range rel.goSetups {
		if g.cacheDisabled {
			findings = append(findings, toolutil.Finding{
				RuleID:  "CI-03",
				File:    rel.rel,
				Line:    g.line,
				Message: "发版工作流在 actions/setup-go 中显式禁用了缓存 (cache: false)，无法复用日常 CI 的 Go 缓存",
				FixHint: "移除 cache: false 并对齐 ci.yml 的 cache-dependency-path 口径",
			})
			continue
		}
		if !ciPaths[g.depPath] {
			findings = append(findings, toolutil.Finding{
				RuleID:  "CI-03",
				File:    rel.rel,
				Line:    g.line,
				Message: "发版工作流 actions/setup-go 的 cache-dependency-path 与 ci.yml 不一致，会导致 Go 缓存键无法互通",
				FixHint: "统一 ci.yml 与 " + rel.rel + " 中 actions/setup-go 的 cache-dependency-path 配置",
			})
		}
	}
	return findings
}

func compareNodeCacheParity(ci, rel workflowCacheSummary) []toolutil.Finding {
	if len(ci.nodeInstallJobs) == 0 || len(rel.nodeInstallJobs) == 0 {
		return nil
	}
	var findings []toolutil.Finding
	for _, n := range ci.nodeSetups {
		if ci.nodeInstallJobs[n.job] && n.cache == "" {
			findings = append(findings, toolutil.Finding{
				RuleID:  "CI-03",
				File:    ci.rel,
				Line:    n.line,
				Message: "日常 CI 工作流执行了前端依赖安装但 actions/setup-node 未启用 cache，无法与发版流互通前端缓存",
				FixHint: "在 ci.yml 的 actions/setup-node 中设置与发版流一致的 cache（如 cache: 'pnpm'）",
			})
		}
	}
	for _, n := range rel.nodeSetups {
		if rel.nodeInstallJobs[n.job] && n.cache == "" {
			findings = append(findings, toolutil.Finding{
				RuleID:  "CI-03",
				File:    rel.rel,
				Line:    n.line,
				Message: "发版工作流执行了前端依赖安装但 actions/setup-node 未启用 cache，无法复用日常 CI 前端缓存",
				FixHint: "在 actions/setup-node 中设置与 ci.yml 一致的 cache（如 cache: 'pnpm'）",
			})
		}
	}
	return findings
}
