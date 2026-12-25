package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAP01HardcodedTimeoutGoNegativeAndPositive(t *testing.T) {
	write := func(t *testing.T, root, rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("rejects hardcoded http.Client Timeout literal", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "pkg/pub/client.go", `package pub

import (
	"net/http"
	"time"
)

func NewClient() *http.Client {
	return &http.Client{Timeout: 5 * time.Second}
}
`)
		assertHitsRule(t, root, "AP-01")
	})

	t.Run("rejects hardcoded context.WithTimeout literal in host code", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "pkg/pub/fetch.go", `package pub

import (
	"context"
	"time"
)

func Fetch(ctx context.Context) context.CancelFunc {
	_, cancel := context.WithTimeout(ctx, 3000*time.Millisecond)
	return cancel
}
`)
		assertHitsRule(t, root, "AP-01")
	})

	t.Run("rejects bare unit literal context.WithTimeout", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "pkg/pub/bare.go", `package pub

import (
	"context"
	"time"
)

func Fetch(ctx context.Context) context.CancelFunc {
	_, cancel := context.WithTimeout(ctx, time.Second)
	return cancel
}
`)
		assertHitsRule(t, root, "AP-01")
	})

	t.Run("allows named constant configurable field and zero timeout", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "pkg/pub/good.go", `package pub

import (
	"context"
	"net/http"
	"time"
)

const defaultRequestBudget = 30 * time.Second

type Config struct {
	Timeout time.Duration
}

func NewClients(cfg Config) (*http.Client, *http.Client, *http.Client) {
	c1 := &http.Client{Timeout: defaultRequestBudget}
	c2 := &http.Client{Timeout: cfg.Timeout}
	c3 := &http.Client{Timeout: 0}
	return c1, c2, c3
}

func WithBudget(ctx context.Context, budget time.Duration) context.CancelFunc {
	_, cancel := context.WithTimeout(ctx, budget)
	return cancel
}
`)
		// Also verify test files are exempt from AP-01.
		write(t, root, "pkg/pub/good_test.go", `package pub

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestSomething(t *testing.T) {
	_ = &http.Client{Timeout: 5 * time.Second}
	_, c := context.WithTimeout(context.Background(), 2*time.Second)
	c()
}
`)
		if findings := auditRepo(root); len(findings) > 0 {
			t.Fatalf("expected 0 findings for valid budget/constant/test usage, got: %+v", findings)
		}
	})
}

func TestAP01HardcodedAbortSignalTimeoutTypeScript(t *testing.T) {
	write := func(t *testing.T, root, rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("rejects raw numeric literal in AbortSignal.timeout", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "tsconfig.json", `{"compilerOptions":{"strict":true}}`)
		write(t, root, "src/http.ts", "export function load(url: string) {\n  return fetch(url, { signal: AbortSignal.timeout(5000) });\n}\n")
		assertHitsRule(t, root, "AP-01")
	})

	t.Run("allows configurable variable or named constant in AbortSignal.timeout and ignores comments/tests", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "tsconfig.json", `{"compilerOptions":{"strict":true}}`)
		write(t, root, "src/http.ts", `const DEFAULT_BUDGET_MS = 30000;
// Example not executed: AbortSignal.timeout(5000)
export function load(url: string, timeoutMs: number = DEFAULT_BUDGET_MS) {
  return fetch(url, { signal: AbortSignal.timeout(timeoutMs) });
}
`)
		write(t, root, "src/http.test.ts", `export function runTest(url: string) {
  return fetch(url, { signal: AbortSignal.timeout(2000) });
}
`)
		if findings := auditRepo(root); len(findings) > 0 {
			t.Fatalf("expected 0 findings for configurable AbortSignal.timeout, got: %+v", findings)
		}
	})
}

func TestCI01ConcurrencyGroupEventDistinction(t *testing.T) {
	write := func(t *testing.T, root, rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("rejects shared push+PR concurrency group without event_name in ci.yml", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/ci.yml", `name: CI
on:
  push:
    paths-ignore:
      - '**/*.md'
  pull_request:
    paths-ignore:
      - '**/*.md'
concurrency:
  group: ${{ github.workflow }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  t:
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
`)
		assertHitsRule(t, root, "CI-01")
	})

	t.Run("rejects shared push+PR concurrency group without event_name in doc-check.yml", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/doc-check.yml", `name: Doc Check
on:
  push:
    branches: [main]
  pull_request:
    branches: [main]
concurrency:
  group: ${{ github.workflow }}-${{ github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`)
		assertHitsRule(t, root, "CI-01")
	})

	t.Run("passes when group distinguishes github.event_name", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/ci.yml", `name: CI
on:
  push:
    paths-ignore:
      - '**/*.md'
  pull_request:
    paths-ignore:
      - '**/*.md'
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  t:
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
`)
		write(t, root, ".github/workflows/doc-check.yml", `name: Doc Check
on:
  push:
    branches: [main]
  pull_request:
    branches: [main]
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`)
		if findings := auditRepo(root); len(findings) > 0 {
			t.Fatalf("expected 0 findings with github.event_name in concurrency.group, got: %+v", findings)
		}
	})

	t.Run("passes when cancel-in-progress is false", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/doc-check.yml", `name: Doc Check
on:
  push:
  pull_request:
concurrency:
  group: ${{ github.workflow }}-${{ github.ref_name }}
  cancel-in-progress: false
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`)
		if findings := auditRepo(root); len(findings) > 0 {
			t.Fatalf("expected 0 findings when cancel-in-progress is false, got: %+v", findings)
		}
	})
}
