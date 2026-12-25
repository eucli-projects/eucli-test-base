package contractkit

import (
	"fmt"
	"net/url"
	"path"
	"strings"
	"testing"
	"unicode/utf8"
)

func soundPathPolicy(input string) (PolicyDecision, error) {
	if len(input) == 0 || len(input) > 4096 || strings.TrimSpace(input) == "" {
		return PolicyDecision{Allowed: false, Reason: "empty or oversized"}, nil
	}
	if !utf8.ValidString(input) || strings.ContainsRune(input, '\x00') {
		return PolicyDecision{Allowed: false, Reason: "invalid encoding or nul"}, nil
	}
	// Iteratively decode percent-encoding (catching double encoding) with bounded rounds.
	decoded := input
	for i := 0; i < 3; i++ {
		next, err := url.PathUnescape(decoded)
		if err != nil {
			return PolicyDecision{Allowed: false, Reason: "malformed percent encoding"}, fmt.Errorf("malformed percent encoding: %w", err)
		}
		if next == decoded {
			break
		}
		decoded = next
	}
	if strings.Count(decoded, "(") > 64 || strings.Count(decoded, "{") > 64 {
		return PolicyDecision{Allowed: false, Reason: "excessive nesting"}, nil
	}
	norm := strings.ReplaceAll(decoded, `\`, "/")
	if strings.HasPrefix(norm, "/") || strings.Contains(norm, ":") {
		return PolicyDecision{Allowed: false, Reason: "absolute or prefixed path"}, nil
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return PolicyDecision{Allowed: false, Reason: "traversal segment"}, nil
		}
	}
	cleaned := path.Clean(norm)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return PolicyDecision{Allowed: false, Reason: "escaped root"}, nil
	}
	return PolicyDecision{Allowed: true, Reason: "safe relative path"}, nil
}

func soundCommandPolicy(input string) (PolicyDecision, error) {
	if len(input) == 0 || len(input) > 4096 || strings.TrimSpace(input) == "" {
		return PolicyDecision{Allowed: false, Reason: "empty or oversized"}, nil
	}
	if !utf8.ValidString(input) || strings.ContainsAny(input, "\x00\r\n;|&`$><()") {
		return PolicyDecision{Allowed: false, Reason: "shell metacharacters or control bytes"}, nil
	}
	fields := strings.Fields(input)
	if len(fields) == 0 {
		return PolicyDecision{Allowed: false, Reason: "no command"}, nil
	}
	if fields[0] == "sh" || fields[0] == "bash" || fields[0] == "cmd" || fields[0] == "powershell" {
		return PolicyDecision{Allowed: false, Reason: "nested shell forbidden"}, nil
	}
	return PolicyDecision{Allowed: true, Reason: "safe allowlisted command"}, nil
}

func TestVerifySecurityPolicyPositivePathAndCommand(t *testing.T) {
	pathSuite := PolicyTestSuite{
		DenyVectors: DefaultPathBypassVectors(),
		AllowVectors: []PolicyVector{
			{Name: "simple-relative", Input: "docs/guide.md"},
			{Name: "spaces-and-cjk", Input: "报告 2026/季度 总结.md"},
			{Name: "nested-safe", Input: "assets/icons/logo-v2.svg"},
		},
		MalformedVectors: DefaultMalformedPolicyInputs(),
	}
	if err := VerifySecurityPolicy(soundPathPolicy, pathSuite); err != nil {
		t.Fatalf("sound path policy should pass VerifySecurityPolicy, got: %v", err)
	}

	cmdSuite := PolicyTestSuite{
		DenyVectors: DefaultCommandBypassVectors(),
		AllowVectors: []PolicyVector{
			{Name: "status-with-flag", Input: "git status --short"},
			{Name: "unicode-arg", Input: "echo 你好世界 --verbose"},
		},
		MalformedVectors: DefaultMalformedPolicyInputs(),
	}
	if err := VerifySecurityPolicy(soundCommandPolicy, cmdSuite); err != nil {
		t.Fatalf("sound command policy should pass VerifySecurityPolicy, got: %v", err)
	}
}

func TestVerifySecurityPolicyNegativeProofs(t *testing.T) {
	baseSuite := PolicyTestSuite{
		DenyVectors: DefaultPathBypassVectors(),
		AllowVectors: []PolicyVector{
			{Name: "cjk-with-space", Input: "报告 2026/文档.md"},
		},
		MalformedVectors: DefaultMalformedPolicyInputs(),
	}

	t.Run("catches bypass-leaking evaluator", func(t *testing.T) {
		leaky := func(input string) (PolicyDecision, error) {
			if strings.Contains(input, "%2e%2e") {
				// Bug: forgot to URL-decode before checking ..
				return PolicyDecision{Allowed: true}, nil
			}
			return soundPathPolicy(input)
		}
		if err := VerifySecurityPolicy(leaky, baseSuite); err == nil {
			t.Fatal("expected bypass-leaking evaluator to fail VerifySecurityPolicy")
		}
	})

	t.Run("catches false-positive over-blocking evaluator", func(t *testing.T) {
		overStrict := func(input string) (PolicyDecision, error) {
			if strings.Contains(input, " ") {
				return PolicyDecision{Allowed: false, Reason: "no spaces"}, nil
			}
			return soundPathPolicy(input)
		}
		if err := VerifySecurityPolicy(overStrict, baseSuite); err == nil {
			t.Fatal("expected false-positive over-blocking evaluator to fail VerifySecurityPolicy")
		}
	})

	t.Run("catches fail-open parser on malformed/deeply-nested input", func(t *testing.T) {
		failOpen := func(input string) (PolicyDecision, error) {
			if strings.Count(input, "(") > 100 {
				// Bug: parser bailed out and defaulted to allow!
				return PolicyDecision{Allowed: true}, nil
			}
			return soundPathPolicy(input)
		}
		if err := VerifySecurityPolicy(failOpen, baseSuite); err == nil {
			t.Fatal("expected fail-open evaluator to fail VerifySecurityPolicy")
		}
	})
}
