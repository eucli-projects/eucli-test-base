package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type scenarioReport struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Details string `json:"details,omitempty"`
	Error   string `json:"error,omitempty"`
}

type subprocessReport struct {
	Passed    bool             `json:"passed"`
	Scenarios []scenarioReport `json:"scenarios"`
}

func TestMain(m *testing.M) {
	if mode := os.Getenv(helperModeEnvVar); mode != "" {
		os.Exit(runHelperMode(mode, os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

func TestHelpAndInvalidFlags(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("expected --help exit 0, got %d (stderr=%s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "max-output-bytes") {
		t.Fatalf("expected help output to mention max-output-bytes, got:\n%s", out.String())
	}

	for _, args := range [][]string{
		{"--max-output-bytes", "0"},
		{"--max-lines-per-sec", "0"},
		{"--max-total-lines", "0"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := run(args, &out, &errBuf); code != 2 {
			t.Fatalf("expected exit 2 for invalid args %v, got %d", args, code)
		}
	}
}

func TestAllThreeSubprocessScenariosPassCrossPlatform(t *testing.T) {
	tmp := t.TempDir()
	var out, errBuf bytes.Buffer
	code := run([]string{
		"--root", tmp,
		"--max-output-bytes", "2048",
		"--max-lines-per-sec", "40",
		"--max-total-lines", "80",
		"--json",
	}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected verify-subprocess to pass (exit 0), got %d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errBuf.String())
	}

	var rep subprocessReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, out.String())
	}
	if !rep.Passed || len(rep.Scenarios) != 3 {
		t.Fatalf("expected passed=true with 3 scenarios, got %+v", rep)
	}

	wantNames := map[string]bool{
		"output-volume-truncation":           false,
		"line-rate-cap":                      false,
		"process-tree-cascading-termination": false,
	}
	for _, sc := range rep.Scenarios {
		if !sc.Passed {
			t.Fatalf("scenario %q failed: %+v", sc.Name, sc)
		}
		if _, ok := wantNames[sc.Name]; ok {
			wantNames[sc.Name] = true
		}
	}
	for name, seen := range wantNames {
		if !seen {
			t.Fatalf("missing required scenario %q in report: %+v", name, rep.Scenarios)
		}
	}
}

func TestLineCapWriterDrainsWithoutBlockingAndEnforcesLimit(t *testing.T) {
	w := newRateLimitedLineWriter(20, 35)
	var input bytes.Buffer
	for i := 0; i < 500; i++ {
		input.WriteString("burst-line-payload\n")
	}
	n, err := w.Write(input.Bytes())
	if err != nil || n != input.Len() {
		t.Fatalf("expected full non-blocking write (%d bytes), got n=%d err=%v", input.Len(), n, err)
	}
	w.Flush()
	total, kept, dropped := w.Stats()
	if total != 500 {
		t.Fatalf("expected 500 total lines seen, got %d", total)
	}
	if kept <= 0 || kept > 35 {
		t.Fatalf("expected 0 < kept <= 35, got %d", kept)
	}
	if dropped == 0 || kept+dropped != total {
		t.Fatalf("expected dropped > 0 and kept+dropped==total, got total=%d kept=%d dropped=%d", total, kept, dropped)
	}
}
