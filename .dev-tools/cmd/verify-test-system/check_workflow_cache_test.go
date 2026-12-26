package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkflowBuildCacheParityRule(t *testing.T) {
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

	const validDocCheck = `name: Doc Check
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
`

	t.Run("rejects/rust-missing-shared-key", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/doc-check.yml", validDocCheck)
		write(t, root, ".github/workflows/ci.yml", `name: CI
on:
  push:
    branches: [main]
    paths-ignore: ['**/*.md']
  pull_request:
    branches: [main]
    paths-ignore: ['**/*.md']
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  verify:
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0
      - uses: dtolnay/rust-toolchain@stable
      - uses: Swatinem/rust-cache@v2
        with:
          workspaces: src-tauri
`)
		write(t, root, ".github/workflows/release.yml", `name: Release
on:
  workflow_dispatch:
jobs:
  build:
    steps:
      - uses: actions/checkout@v7
      - uses: dtolnay/rust-toolchain@stable
      - uses: Swatinem/rust-cache@v2
        with:
          workspaces: src-tauri
`)
		assertHitsRule(t, root, "CI-03")
	})

	t.Run("rejects/rust-mismatched-shared-key", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/doc-check.yml", validDocCheck)
		write(t, root, ".github/workflows/ci.yml", `name: CI
on:
  push:
    branches: [main]
    paths-ignore: ['**/*.md']
jobs:
  verify:
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0
      - uses: dtolnay/rust-toolchain@stable
      - uses: Swatinem/rust-cache@v2
        with:
          workspaces: src-tauri
          shared-key: rust-tauri
`)
		write(t, root, ".github/workflows/release.yml", `name: Release
on:
  workflow_dispatch:
jobs:
  build:
    steps:
      - uses: actions/checkout@v7
      - uses: dtolnay/rust-toolchain@stable
      - uses: Swatinem/rust-cache@v2
        with:
          workspaces: src-tauri
          shared-key: release-rust-tauri
`)
		assertHitsRule(t, root, "CI-03")
	})

	t.Run("rejects/rust-release-missing-cache-step", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/doc-check.yml", validDocCheck)
		write(t, root, ".github/workflows/ci.yml", `name: CI
on:
  push:
    branches: [main]
    paths-ignore: ['**/*.md']
jobs:
  verify:
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0
      - uses: dtolnay/rust-toolchain@stable
      - uses: Swatinem/rust-cache@v2
        with:
          workspaces: src-tauri
          shared-key: rust-tauri
`)
		write(t, root, ".github/workflows/release.yml", `name: Release
on:
  workflow_dispatch:
jobs:
  build:
    steps:
      - uses: actions/checkout@v7
      - uses: dtolnay/rust-toolchain@stable
      - run: cargo build --release
`)
		assertHitsRule(t, root, "CI-03")
	})

	t.Run("rejects/rust-divergent-key-on-release", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/doc-check.yml", validDocCheck)
		write(t, root, ".github/workflows/ci.yml", `name: CI
on:
  push:
    branches: [main]
    paths-ignore: ['**/*.md']
jobs:
  verify:
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0
      - uses: dtolnay/rust-toolchain@stable
      - uses: Swatinem/rust-cache@v2
        with:
          shared-key: rust-cli
          key: linux
`)
		write(t, root, ".github/workflows/release.yml", `name: Release
on:
  workflow_dispatch:
jobs:
  build:
    steps:
      - uses: actions/checkout@v7
      - uses: dtolnay/rust-toolchain@stable
      - uses: Swatinem/rust-cache@v2
        with:
          shared-key: rust-cli
          key: release-linux
`)
		assertHitsRule(t, root, "CI-03")
	})

	t.Run("rejects/go-cache-disabled-in-release", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/doc-check.yml", validDocCheck)
		write(t, root, ".github/workflows/ci.yml", `name: CI
on:
  push:
    branches: [main]
    paths-ignore: ['**/*.md']
jobs:
  verify:
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0
      - uses: actions/setup-go@v7
        with:
          go-version: '^1.22.0'
          cache-dependency-path: '**/go.sum'
`)
		write(t, root, ".github/workflows/release-cli.yml", `name: Release CLI
on:
  workflow_dispatch:
jobs:
  build:
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version: '^1.22.0'
          cache: false
`)
		assertHitsRule(t, root, "CI-03")
	})

	t.Run("rejects/go-mismatched-cache-dependency-path", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/doc-check.yml", validDocCheck)
		write(t, root, ".github/workflows/ci.yml", `name: CI
on:
  push:
    branches: [main]
    paths-ignore: ['**/*.md']
jobs:
  verify:
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0
      - uses: actions/setup-go@v7
        with:
          go-version: '^1.22.0'
          cache-dependency-path: '**/go.sum'
`)
		write(t, root, ".github/workflows/release-app.yml", `name: Release App
on:
  workflow_dispatch:
jobs:
  build:
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version: '^1.22.0'
          cache-dependency-path: backend-go/go.sum
`)
		assertHitsRule(t, root, "CI-03")
	})

	t.Run("rejects/node-pnpm-install-missing-cache-in-release", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/doc-check.yml", validDocCheck)
		write(t, root, ".github/workflows/ci.yml", `name: CI
on:
  push:
    branches: [main]
    paths-ignore: ['**/*.md']
jobs:
  verify:
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0
      - uses: actions/setup-node@v7
        with:
          node-version: '24'
          cache: 'pnpm'
      - run: pnpm install --frozen-lockfile
`)
		write(t, root, ".github/workflows/release.yml", `name: Release
on:
  workflow_dispatch:
jobs:
  build:
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-node@v7
        with:
          node-version: '24'
      - run: pnpm install --frozen-lockfile
`)
		assertHitsRule(t, root, "CI-03")
	})

	t.Run("passes/aligned-rust-go-node-caches", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/doc-check.yml", validDocCheck)
		write(t, root, ".github/workflows/ci.yml", `name: CI
on:
  push:
    branches: [main]
    paths-ignore: ['**/*.md']
  pull_request:
    branches: [main]
    paths-ignore: ['**/*.md']
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  verify:
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0
      - uses: actions/setup-node@v7
        with:
          node-version: '24'
          cache: 'pnpm'
      - uses: actions/setup-go@v7
        with:
          go-version: '^1.22.0'
          cache-dependency-path: '**/go.sum'
      - uses: dtolnay/rust-toolchain@stable
        with:
          components: clippy
      - uses: Swatinem/rust-cache@v2
        with:
          workspaces: src-tauri
          shared-key: rust-tauri
      - run: pnpm install --frozen-lockfile
`)
		write(t, root, ".github/workflows/release-app.yml", `name: Release App
on:
  workflow_dispatch:
jobs:
  build:
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-node@v7
        with:
          node-version: '24'
          cache: 'pnpm'
      - uses: actions/setup-go@v7
        with:
          go-version: '^1.22.0'
          cache-dependency-path: '**/go.sum'
      - uses: dtolnay/rust-toolchain@stable
      - uses: Swatinem/rust-cache@v2
        with:
          workspaces: src-tauri
          shared-key: rust-tauri
      - run: pnpm install --frozen-lockfile
`)
		write(t, root, ".github/workflows/release-cli.yml", `name: Release CLI
on:
  workflow_dispatch:
jobs:
  build:
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version: '^1.22.0'
          cache-dependency-path: '**/go.sum'
`)
		if findings := auditRepo(root); len(findings) > 0 {
			t.Fatalf("expected 0 findings for aligned caches, got: %+v", findings)
		}
	})

	t.Run("passes/script-only-node-and-distinct-subworkspace-cli-release", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/doc-check.yml", validDocCheck)
		write(t, root, ".github/workflows/ci.yml", `name: CI
on:
  push:
    branches: [main]
    paths-ignore: ['**/*.md']
jobs:
  verify:
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0
      - uses: actions/setup-node@v7
        with:
          node-version: '24'
      - uses: dtolnay/rust-toolchain@stable
      - uses: Swatinem/rust-cache@v2
        with:
          shared-key: rust-host
          workspaces: |
            src-tauri
            fastwindow-cli
`)
		write(t, root, ".github/workflows/release-host.yml", `name: Release Host
on:
  workflow_dispatch:
jobs:
  build:
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-node@v7
        with:
          node-version: '24'
      - uses: dtolnay/rust-toolchain@stable
      - uses: Swatinem/rust-cache@v2
        with:
          shared-key: rust-host
          workspaces: |
            src-tauri
            fastwindow-cli
`)
		write(t, root, ".github/workflows/release-cli.yml", `name: Release CLI
on:
  workflow_dispatch:
jobs:
  build:
    steps:
      - uses: actions/checkout@v7
      - uses: dtolnay/rust-toolchain@stable
      - uses: Swatinem/rust-cache@v2
        with:
          shared-key: rust-cli
          workspaces: fastwindow-cli
`)
		if findings := auditRepo(root); len(findings) > 0 {
			t.Fatalf("expected 0 findings for distinct sub-workspace CLI release and script-only node, got: %+v", findings)
		}
	})

	t.Run("passes/multi-job-ci-where-only-desktop-job-installs-pnpm", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/doc-check.yml", validDocCheck)
		write(t, root, ".github/workflows/ci.yml", `name: CI
on:
  push:
    branches: [main]
    paths-ignore: ['**/*.md']
jobs:
  go-job:
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0
      - uses: actions/setup-node@v7
        with:
          node-version: 22
      - run: node scripts/check.mjs
  desktop-job:
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0
      - uses: actions/setup-node@v7
        with:
          node-version: 22
          cache: pnpm
          cache-dependency-path: desktop/pnpm-lock.yaml
      - run: pnpm --dir desktop install --frozen-lockfile
`)
		write(t, root, ".github/workflows/release-app.yml", `name: Release App
on:
  workflow_dispatch:
jobs:
  build:
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-node@v7
        with:
          node-version: 22
          cache: pnpm
          cache-dependency-path: desktop/pnpm-lock.yaml
      - run: pnpm --dir desktop install --frozen-lockfile
`)
		if findings := auditRepo(root); len(findings) > 0 {
			t.Fatalf("expected 0 findings when script-only job omits node cache while desktop job enables it, got: %+v", findings)
		}
	})
}
