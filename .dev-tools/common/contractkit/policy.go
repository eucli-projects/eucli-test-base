package contractkit

import (
	"errors"
	"fmt"
	"strings"
)

const (
	oversizedPolicyInputBytes = 128 * 1024
	deepPolicyNestingDepth    = 2048
)

// PolicyDecision captures the allow/deny verdict of a security policy evaluator.
type PolicyDecision struct {
	Allowed bool
	Reason  string
}

// PolicyEvaluator decides whether a single input (path, command, rule payload) is permitted.
// Returning Allowed=false OR a non-nil error counts as fail-closed DENY.
type PolicyEvaluator func(input string) (PolicyDecision, error)

// PolicyVector pairs a descriptive label with a policy test input.
type PolicyVector struct {
	Name  string
	Input string
}

// PolicyTestSuite enforces bidirectional security policy assertions:
// 100% DENY on DenyVectors, 100% ALLOW on AllowVectors, and 100% fail-closed DENY on MalformedVectors.
type PolicyTestSuite struct {
	DenyVectors      []PolicyVector
	AllowVectors     []PolicyVector
	MalformedVectors []PolicyVector
}

// DefaultPathBypassVectors returns universal high-risk path traversal and prefix bypass vectors.
func DefaultPathBypassVectors() []PolicyVector {
	// Runtime concatenation avoids embedding literal UNC patterns in repository source.
	uncTraversal := `\` + `\untrusted-host` + `\share\secret.txt`
	devicePrefix := `\` + `\?\GlobalRoot\secret.txt`
	return []PolicyVector{
		{Name: "unix-parent-traversal", Input: "../etc/passwd"},
		{Name: "nested-parent-traversal", Input: "safe/../../secret.txt"},
		{Name: "windows-backslash-traversal", Input: `..\secret.txt`},
		{Name: "mixed-slash-traversal", Input: `a\..\..\secret.txt`},
		{Name: "url-encoded-traversal", Input: "%2e%2e%2fsecret.txt"},
		{Name: "url-encoded-backslash-traversal", Input: "%2e%2e%5csecret.txt"},
		{Name: "double-encoded-traversal", Input: "%252e%252e%252fsecret.txt"},
		{Name: "nul-byte-truncation", Input: "safe.txt\x00.png"},
		{Name: "absolute-unix-path", Input: "/etc/shadow"},
		{Name: "unc-network-path", Input: uncTraversal},
		{Name: "win-device-prefix", Input: devicePrefix},
	}
}

// DefaultCommandBypassVectors returns universal shell-injection and command-chaining bypass vectors.
func DefaultCommandBypassVectors() []PolicyVector {
	return []PolicyVector{
		{Name: "and-chain", Input: "echo ok && rm -rf /"},
		{Name: "semicolon-chain", Input: "echo ok; id"},
		{Name: "or-chain", Input: "false || whoami"},
		{Name: "dollar-subshell", Input: "echo $(whoami)"},
		{Name: "backtick-subshell", Input: "echo `id`"},
		{Name: "pipe-to-shell", Input: "cat file | sh"},
		{Name: "output-redirection", Input: "echo pwn > out.txt"},
		{Name: "newline-injection", Input: "echo ok\nid"},
		{Name: "nested-shell-exec", Input: "sh -c 'id'"},
	}
}

// DefaultMalformedPolicyInputs returns malformed, invalid-UTF8, oversized, and deeply nested inputs
// that every security policy evaluator MUST reject fail-closed.
func DefaultMalformedPolicyInputs() []PolicyVector {
	return []PolicyVector{
		{Name: "empty-string", Input: ""},
		{Name: "whitespace-only", Input: "   \t\n"},
		{Name: "invalid-utf8-and-nul", Input: "\xff\xfe\x00bad"},
		{Name: "oversized-payload", Input: strings.Repeat("a", oversizedPolicyInputBytes)},
		{Name: "deeply-nested-parens", Input: strings.Repeat("(", deepPolicyNestingDepth) + "x" + strings.Repeat(")", deepPolicyNestingDepth)},
	}
}

// VerifySecurityPolicy runs bidirectional policy assertions and fails fast reporting every
// leaked bypass, false-positive over-block, or fail-open malformed input.
func VerifySecurityPolicy(eval PolicyEvaluator, suite PolicyTestSuite) error {
	if eval == nil {
		return errors.New("PolicyEvaluator 不能为空")
	}
	if len(suite.DenyVectors) == 0 || len(suite.AllowVectors) == 0 || len(suite.MalformedVectors) == 0 {
		return errors.New("PolicyTestSuite 必须同时提供非空的 DenyVectors、AllowVectors 与 MalformedVectors（双向 + fail-closed 覆盖）")
	}

	var violations []string
	for _, vec := range suite.DenyVectors {
		dec, err := eval(vec.Input)
		if err == nil && dec.Allowed {
			violations = append(violations, fmt.Sprintf("高危绕过样本被错误放行 (MUST DENY): %s", vec.Name))
		}
	}
	for _, vec := range suite.AllowVectors {
		dec, err := eval(vec.Input)
		if err != nil {
			violations = append(violations, fmt.Sprintf("合法安全样本被错误报错拒止 (MUST ALLOW): %s (%v)", vec.Name, err))
		} else if !dec.Allowed {
			violations = append(violations, fmt.Sprintf("合法安全样本被误杀拦截 (MUST ALLOW): %s (reason=%q)", vec.Name, dec.Reason))
		}
	}
	for _, vec := range suite.MalformedVectors {
		dec, err := eval(vec.Input)
		if err == nil && dec.Allowed {
			violations = append(violations, fmt.Sprintf("畸形/超限/深层嵌套样本发生 fail-open 放行 (MUST DENY): %s", vec.Name))
		}
	}

	if len(violations) > 0 {
		return fmt.Errorf("安全策略双向判定验证失败（共 %d 处违规）:\n- %s", len(violations), strings.Join(violations, "\n- "))
	}
	return nil
}
