package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"eucli-test-base-devtools/common/toolutil"
)

var (
	timeDurationUnitNames = map[string]bool{
		"Nanosecond":  true,
		"Microsecond": true,
		"Millisecond": true,
		"Second":      true,
		"Minute":      true,
		"Hour":        true,
	}
	abortSignalTimeoutLitRe = regexp.MustCompile(`\bAbortSignal\s*\.\s*timeout\s*\(\s*([0-9][0-9_]*(?:\s*[*+\-/]\s*[0-9][0-9_]*)*)\s*\)`)
)

// checkAntiPatterns enforces static anti-pattern rules (currently AP-01:
// hardcoded one-size-fits-all timeout literals in Go & TypeScript/JS wrappers).
func checkAntiPatterns(absRoot string) []toolutil.Finding {
	var findings []toolutil.Finding
	checkTS := pathFileExists(filepath.Join(absRoot, "tsconfig.json"))

	_ = filepath.WalkDir(absRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if p != absRoot && (isIgnoredWalkDir(d.Name()) || d.Name() == "testdata" || d.Name() == "__tests__") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(absRoot, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		name := d.Name()

		if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			findings = append(findings, inspectGoAntiPatterns(p, relSlash)...)
			return nil
		}
		if checkTS && isNonTestJSTSFile(name) {
			findings = append(findings, inspectTSAntiPatterns(p, relSlash)...)
		}
		return nil
	})
	return findings
}

func isNonTestJSTSFile(name string) bool {
	lower := strings.ToLower(name)
	if !isJSTSExt(filepath.Ext(lower)) {
		return false
	}
	return !strings.Contains(lower, ".test.") && !strings.Contains(lower, ".spec.")
}

func inspectGoAntiPatterns(absPath, relSlash string) []toolutil.Finding {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, absPath, nil, 0)
	if err != nil {
		return nil
	}
	aliasToImport := buildImportAliasMap(file)
	var findings []toolutil.Finding

	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CompositeLit:
			if f, hit := inspectHTTPClientTimeout(fset, node, relSlash, aliasToImport); hit {
				findings = append(findings, f)
			}
		case *ast.CallExpr:
			if f, hit := inspectContextTimeoutLiteral(fset, node, relSlash, aliasToImport); hit {
				findings = append(findings, f)
			}
		}
		return true
	})
	return findings
}

func inspectHTTPClientTimeout(fset *token.FileSet, comp *ast.CompositeLit, relSlash string, aliases map[string]string) (toolutil.Finding, bool) {
	if !isSelectorFromPkg(comp.Type, aliases, "net/http", "Client") {
		return toolutil.Finding{}, false
	}
	for _, elt := range comp.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "Timeout" {
			continue
		}
		if isRawDurationLiteral(kv.Value, aliases) {
			return ap01Finding(
				relSlash,
				fset.Position(kv.Pos()).Line,
				"检测到一刀切硬编码超时（http.Client.Timeout 直接内联数字字面量时长）",
				"将超时提取为可配置字段、调用方预算参数或具名超时常量，避免共享客户端强杀合法长任务",
			), true
		}
	}
	return toolutil.Finding{}, false
}

func inspectContextTimeoutLiteral(fset *token.FileSet, call *ast.CallExpr, relSlash string, aliases map[string]string) (toolutil.Finding, bool) {
	if len(call.Args) < 2 {
		return toolutil.Finding{}, false
	}
	if !isSelectorFromPkg(call.Fun, aliases, "context", "WithTimeout") &&
		!isSelectorFromPkg(call.Fun, aliases, "context", "WithTimeoutCause") {
		return toolutil.Finding{}, false
	}
	if !isRawDurationLiteral(call.Args[1], aliases) {
		return toolutil.Finding{}, false
	}
	return ap01Finding(
		relSlash,
		fset.Position(call.Pos()).Line,
		"检测到一刀切硬编码超时（context.WithTimeout 直接内联数字字面量时长）",
		"改为由调用方按操作类型传入预算参数、配置字段或具名预算常量（长任务优先使用活动看门狗超时）",
	), true
}

func isSelectorFromPkg(expr ast.Expr, aliases map[string]string, pkgPath, selName string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != selName {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return aliases[ident.Name] == pkgPath
}

// isRawDurationLiteral reports whether expr is a hardcoded inline duration literal
// (e.g. 5*time.Second, time.Second, time.Duration(5000)) rather than a named constant,
// variable, struct field, or explicit zero (Timeout: 0).
func isRawDurationLiteral(expr ast.Expr, aliases map[string]string) bool {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return isRawDurationLiteral(e.X, aliases)
	case *ast.BasicLit:
		return isNonZeroNumberLit(e)
	case *ast.SelectorExpr:
		return isTimeUnitSelector(e, aliases)
	case *ast.BinaryExpr:
		return isDurationLiteralBinaryExpr(e, aliases)
	case *ast.CallExpr:
		return isDurationConversionOfLiteral(e, aliases)
	default:
		return false
	}
}

func isDurationLiteralBinaryExpr(bin *ast.BinaryExpr, aliases map[string]string) bool {
	switch bin.Op {
	case token.MUL, token.QUO, token.ADD, token.SUB:
		return isPureLiteralOrTimeUnit(bin.X, aliases) && isPureLiteralOrTimeUnit(bin.Y, aliases) &&
			(containsTimeUnit(bin.X, aliases) || containsTimeUnit(bin.Y, aliases))
	default:
		return false
	}
}

func isDurationConversionOfLiteral(call *ast.CallExpr, aliases map[string]string) bool {
	if len(call.Args) != 1 || !isSelectorFromPkg(call.Fun, aliases, "time", "Duration") {
		return false
	}
	return isRawDurationLiteral(call.Args[0], aliases)
}

func isPureLiteralOrTimeUnit(expr ast.Expr, aliases map[string]string) bool {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return isPureLiteralOrTimeUnit(e.X, aliases)
	case *ast.BasicLit:
		return e.Kind == token.INT || e.Kind == token.FLOAT
	case *ast.SelectorExpr:
		return isTimeUnitSelector(e, aliases)
	case *ast.BinaryExpr:
		return isPureLiteralOrTimeUnit(e.X, aliases) && isPureLiteralOrTimeUnit(e.Y, aliases)
	default:
		return false
	}
}

func containsTimeUnit(expr ast.Expr, aliases map[string]string) bool {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return containsTimeUnit(e.X, aliases)
	case *ast.SelectorExpr:
		return isTimeUnitSelector(e, aliases)
	case *ast.BinaryExpr:
		return containsTimeUnit(e.X, aliases) || containsTimeUnit(e.Y, aliases)
	default:
		return false
	}
}

func isTimeUnitSelector(sel *ast.SelectorExpr, aliases map[string]string) bool {
	ident, ok := sel.X.(*ast.Ident)
	if !ok || aliases[ident.Name] != "time" {
		return false
	}
	return timeDurationUnitNames[sel.Sel.Name]
}

func isNonZeroNumberLit(lit *ast.BasicLit) bool {
	if lit.Kind != token.INT && lit.Kind != token.FLOAT {
		return false
	}
	clean := strings.ReplaceAll(lit.Value, "_", "")
	if v, err := strconv.ParseInt(clean, 0, 64); err == nil {
		return v != 0
	}
	if v, err := strconv.ParseFloat(clean, 64); err == nil {
		return v != 0
	}
	return false
}

func inspectTSAntiPatterns(absPath, relSlash string) []toolutil.Finding {
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return nil
	}
	clean := stripJSCommentsPreserveNewlines(string(raw))
	matches := abortSignalTimeoutLitRe.FindAllStringSubmatchIndex(clean, -1)
	if len(matches) == 0 {
		return nil
	}
	findings := make([]toolutil.Finding, 0, len(matches))
	for _, loc := range matches {
		line := 1 + strings.Count(clean[:loc[0]], "\n")
		findings = append(findings, ap01Finding(
			relSlash,
			line,
			"检测到一刀切硬编码超时（AbortSignal.timeout 直接内联数字字面量）",
			"将超时时长改为可配置参数、配置项或具名预算常量，避免共享封装误杀正常长任务",
		))
	}
	return findings
}

func ap01Finding(file string, line int, msg, hint string) toolutil.Finding {
	return toolutil.Finding{
		RuleID:  "AP-01",
		File:    file,
		Line:    line,
		Message: msg,
		FixHint: hint,
	}
}
