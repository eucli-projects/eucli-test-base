package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"eucli-test-base-devtools/common/localinst"
)

type benchReport struct {
	Passed     bool                          `json:"passed"`
	Result     localinst.BenchmarkResult     `json:"result"`
	Comparison *localinst.BaselineComparison `json:"comparison,omitempty"`
	Failure    string                        `json:"failure,omitempty"`
}

func runBenchJSON(t *testing.T, args []string) (int, benchReport, string) {
	t.Helper()
	var out, errBuf bytes.Buffer
	code := run(append(args, "--json"), &out, &errBuf)
	var rep benchReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("expected valid JSON output (code=%d), err=%v\nstdout:\n%s\nstderr:\n%s", code, err, out.String(), errBuf.String())
	}
	return code, rep, errBuf.String()
}

func TestHelpAndInvalidFlagsFailFast(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("expected --help exit 0, got %d (stderr=%s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "max-regression") || !strings.Contains(out.String(), "write-baseline") {
		t.Fatalf("expected help output to document max-regression and write-baseline, got:\n%s", out.String())
	}

	badFlagCases := [][]string{
		{"--samples", "0"},
		{"--warmup", "-1"},
		{"--max-regression", "-0.2"},
		{"--max-median", "-1s"},
		{"--max-p95", "-1s"},
		{"--baseline", filepath.Join(t.TempDir(), "missing.json")},
	}
	for _, args := range badFlagCases {
		out.Reset()
		errBuf.Reset()
		if code := run(args, &out, &errBuf); code != 2 {
			t.Fatalf("expected exit 2 for invalid args %v, got %d (stderr=%s)", args, code, errBuf.String())
		}
	}
}

func TestSelfBenchmarkAbsoluteThresholdAndBaselineLifecycle(t *testing.T) {
	tmp := t.TempDir()
	baseFile := filepath.Join(tmp, "bench-baseline.json")

	// 1. Default built-in self-benchmark + write baseline + generous absolute bounds -> PASS.
	code, rep, _ := runBenchJSON(t, []string{
		"--root", tmp,
		"--name", "core-self",
		"--warmup", "1",
		"--samples", "5",
		"--max-median", "10s",
		"--max-p95", "10s",
		"--write-baseline", baseFile,
	})
	if code != 0 || !rep.Passed {
		t.Fatalf("expected self-benchmark to pass, got code=%d rep=%+v", code, rep)
	}
	if len(rep.Result.Samples) != 5 || rep.Result.Median <= 0 || rep.Result.P95 < rep.Result.Median {
		t.Fatalf("unexpected timing stats: %+v", rep.Result)
	}
	if _, err := os.Stat(baseFile); err != nil {
		t.Fatalf("expected --write-baseline file to exist: %v", err)
	}

	// 2. Compare against saved baseline with generous regression ratio -> PASS.
	code, rep, _ = runBenchJSON(t, []string{
		"--root", tmp,
		"--warmup", "1",
		"--samples", "3",
		"--baseline", baseFile,
		"--max-regression", "5.0",
	})
	if code != 0 || !rep.Passed || rep.Comparison == nil || !rep.Comparison.Passed {
		t.Fatalf("expected baseline comparison pass, got code=%d rep=%+v", code, rep)
	}

	// 3. Impossible absolute threshold (1ns) -> FAIL (exit 1).
	code, rep, _ = runBenchJSON(t, []string{
		"--root", tmp,
		"--warmup", "1",
		"--samples", "3",
		"--max-median", "1ns",
	})
	if code != 1 || rep.Passed {
		t.Fatalf("expected impossible --max-median 1ns to fail with exit 1, got code=%d rep=%+v", code, rep)
	}

	// 4. Tight baseline (1ns) -> baseline regression FAIL (exit 1).
	tightBase := filepath.Join(tmp, "tight-baseline.json")
	if err := localinst.SaveBaseline(tightBase, localinst.BaselineSpec{
		Name:   "tight",
		Median: 1 * time.Nanosecond,
		P95:    1 * time.Nanosecond,
	}); err != nil {
		t.Fatal(err)
	}
	code, rep, _ = runBenchJSON(t, []string{
		"--root", tmp,
		"--warmup", "1",
		"--samples", "3",
		"--baseline", tightBase,
		"--max-regression", "0.25",
	})
	if code != 1 || rep.Passed || rep.Comparison == nil || rep.Comparison.Passed {
		t.Fatalf("expected baseline regression to fail with exit 1, got code=%d rep=%+v", code, rep)
	}
}

func TestExternalCommandModePassAndFailFast(t *testing.T) {
	tmp := t.TempDir()

	// Passing external shell command.
	code, rep, _ := runBenchJSON(t, []string{
		"--root", tmp,
		"--name", "echo-bench",
		"--cmd", "echo bench-ok",
		"--warmup", "1",
		"--samples", "3",
		"--max-median", "10s",
	})
	if code != 0 || !rep.Passed || len(rep.Result.Samples) != 3 {
		t.Fatalf("expected external --cmd pass, got code=%d rep=%+v", code, rep)
	}

	// Failing external shell command must fail fast on warmup/sample.
	var out, errBuf bytes.Buffer
	code = run([]string{
		"--root", tmp,
		"--cmd", "exit 7",
		"--warmup", "1",
		"--samples", "3",
	}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("expected failing --cmd to exit 1, got %d (out=%s err=%s)", code, out.String(), errBuf.String())
	}
}
