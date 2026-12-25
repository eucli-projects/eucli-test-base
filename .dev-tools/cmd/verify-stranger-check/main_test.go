package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"eucli-test-base-devtools/common/toolutil"
)

type strangerReport struct {
	Passed   bool               `json:"passed"`
	Count    int                `json:"count"`
	Findings []toolutil.Finding `json:"findings"`
}

func runStrangerJSON(t *testing.T, args []string) (int, strangerReport) {
	t.Helper()
	var out, errBuf bytes.Buffer
	code := run(append(args, "--json"), &out, &errBuf)
	var rep strangerReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("expected valid JSON output (code=%d), err=%v\nstdout:\n%s\nstderr:\n%s", code, err, out.String(), errBuf.String())
	}
	return code, rep
}

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHelpAndInvalidFlags(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("expected --help exit 0, got %d (stderr=%s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "--forbid-token") {
		t.Fatalf("expected help text to document --forbid-token, got:\n%s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--forbid-file", filepath.Join(t.TempDir(), "missing.txt")}, &out, &errBuf); code != 2 {
		t.Fatalf("expected missing --forbid-file exit 2, got %d", code)
	}
}

func TestNegativeProofAllFourStrangerRules(t *testing.T) {
	// Construct all synthetic traps at runtime so test source remains 100% pure.
	winPathBackslash := "C" + `:\` + "Users" + `\` + "alice" + `\` + "secret.db"
	winPathSlash := "D" + ":/" + "work" + "/private/config.json"
	unixUsersPath := "/" + "Users" + "/alice/workspace"
	unixHomePath := "/" + "home" + "/bob/.config/app"
	uncPath := `\\` + "corpfileserver" + `\` + "teamshare"
	lanIP192 := "192." + "168.10.25"
	lanIP10 := "10." + "42.0.8"
	lanIP172 := "172." + "20.14.9"
	privToken := "Private" + "Codename" + "Omega"

	cases := []struct {
		name      string
		file      string
		content   string
		extraArgs []string
		wantRule  string
		wantLine  int
	}{
		{
			name:     "STRANGER-01 windows backslash drive path in docs",
			file:     "docs/setup.md",
			content:  "# Setup\n\nCopy file from " + winPathBackslash + "\n",
			wantRule: "STRANGER-01",
			wantLine: 3,
		},
		{
			name:     "STRANGER-01 windows forward-slash drive path in config",
			file:     "config.json",
			content:  "{\n  \"dataDir\": \"" + winPathSlash + "\"\n}\n",
			wantRule: "STRANGER-01",
			wantLine: 2,
		},
		{
			name:     "STRANGER-02 macOS /Users path in script",
			file:     "scripts/run.sh",
			content:  "#!/bin/sh\ncd " + unixUsersPath + "\n",
			wantRule: "STRANGER-02",
			wantLine: 2,
		},
		{
			name:     "STRANGER-02 Linux /home path in Go source",
			file:     "app/config.go",
			content:  "package app\nconst defaultDir = \"" + unixHomePath + "\"\n",
			wantRule: "STRANGER-02",
			wantLine: 2,
		},
		{
			name:     "STRANGER-02 UNC share path in docs",
			file:     "README.md",
			content:  "# App\nMount " + uncPath + "\n",
			wantRule: "STRANGER-02",
			wantLine: 2,
		},
		{
			name:     "STRANGER-03 RFC1918 192.168.x.x in config",
			file:     "defaults.yaml",
			content:  "server:\n  endpoint: http://" + lanIP192 + ":8080\n",
			wantRule: "STRANGER-03",
			wantLine: 2,
		},
		{
			name:     "STRANGER-03 RFC1918 10.x.x.x in source",
			file:     "app/net.go",
			content:  "package app\nconst host = \"" + lanIP10 + "\"\n",
			wantRule: "STRANGER-03",
			wantLine: 2,
		},
		{
			name:     "STRANGER-03 RFC1918 172.16-31.x.x in docs",
			file:     "docs/net.md",
			content:  "# Network\nConnect to " + lanIP172 + " directly.\n",
			wantRule: "STRANGER-03",
			wantLine: 2,
		},
		{
			name:      "STRANGER-04 caller-supplied forbidden token",
			file:      "README.md",
			content:   "# Tool\nInternal note for " + strings.ToLower(privToken) + " users.\n",
			extraArgs: []string{"--forbid-token", privToken},
			wantRule:  "STRANGER-04",
			wantLine:  2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, root, tc.file, tc.content)
			args := append([]string{"--root", root}, tc.extraArgs...)
			code, rep := runStrangerJSON(t, args)
			if code == 0 || rep.Passed {
				t.Fatalf("expected non-zero exit & failed report for %s, got code=%d rep=%+v", tc.wantRule, code, rep)
			}
			matched := false
			for _, f := range rep.Findings {
				if f.RuleID == tc.wantRule && f.File == tc.file && f.Line == tc.wantLine {
					if f.FixHint == "" {
						t.Fatalf("finding %+v missing FixHint", f)
					}
					matched = true
					break
				}
			}
			if !matched {
				t.Fatalf("expected finding rule=%s file=%s line=%d, got: %+v", tc.wantRule, tc.file, tc.wantLine, rep.Findings)
			}
		})
	}
}

func TestForbidFileSupportsCommentsAndMultipleTokens(t *testing.T) {
	root := t.TempDir()
	tokA := "Secret" + "OrgAlpha"
	tokB := "Secret" + "ProjectBeta"
	tokenFile := filepath.Join(t.TempDir(), "forbid.txt")
	if err := os.WriteFile(tokenFile, []byte("# comment line\n\n"+tokA+"\n"+tokB+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, root, "docs/guide.md", "# Guide\nUses "+tokB+" internally.\n")

	code, rep := runStrangerJSON(t, []string{"--root", root, "--forbid-file", tokenFile})
	if code == 0 || rep.Count != 1 || rep.Findings[0].RuleID != "STRANGER-04" || rep.Findings[0].Line != 2 {
		t.Fatalf("expected 1 STRANGER-04 hit at line 2, got code=%d rep=%+v", code, rep)
	}
}

func TestPositiveCleanNeutralPlaceholdersAndLoopbackPass(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "README.md", strings.Join([]string{
		"# Clean Project",
		"Work dir: `<工作目录>` or `%APPDATA%/my-app` or `~/.config/my-app`.",
		"Local bind: `http://127.0.0.1:8080` and `http://localhost:3000` or `0.0.0.0:9000`.",
		"Placeholder unix path: `/Users/<username>/workspace` and `/home/<user>/app`.",
		"Public DNS / non-RFC1918: `8.8.8.8`, `172.15.0.1`, `172.32.0.1`, `192.167.1.1`.",
		"Semver tag: `v10.0.0.1`.",
	}, "\n")+"\n")
	writeTestFile(t, root, "pkg/cfg.go", "package pkg\nconst Addr = \"127.0.0.1:8080\"\n")
	// Test files and binary files are skipped cleanly.
	writeTestFile(t, root, "pkg/cfg_test.go", "package pkg\nconst synthetic = \""+"E"+`:\\`+"dev\\x\"\n")
	writeTestFile(t, root, "assets/blob.bin", string([]byte{0x00, 0x01, 0x02})+"C"+`:\Users\alice\bin`)

	code, rep := runStrangerJSON(t, []string{"--root", root, "--forbid-token", "UnrelatedPrivateName"})
	if code != 0 || !rep.Passed || rep.Count != 0 {
		t.Fatalf("expected clean repo to pass with 0 findings, got code=%d rep=%+v", code, rep)
	}
}

func TestSelfRepoPassesStrangerCheckCleanly(t *testing.T) {
	code, rep := runStrangerJSON(t, []string{"--root", "../../.."})
	if code != 0 || !rep.Passed || rep.Count != 0 {
		t.Fatalf("eucli-test-base itself MUST pass verify-stranger-check with 0 findings, got code=%d rep=%+v", code, rep)
	}
}
