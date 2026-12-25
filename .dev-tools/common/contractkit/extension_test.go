package contractkit

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const mockHostHTTPTimeout = 10 * time.Second

type mockExtensionHost struct {
	mu                sync.Mutex
	activeTasks       map[string]bool
	running           map[string]string
	allowCorrupt      bool
	allowMissingManif bool
	allowIDMismatch   bool
	allowZipSlip      bool
	ignoreActiveTask  bool
}

func newMockExtensionHost() *mockExtensionHost {
	return &mockExtensionHost{
		activeTasks: make(map[string]bool),
		running:     make(map[string]string),
	}
}

func (h *mockExtensionHost) adapter() ExtensionHostAdapter {
	return ExtensionHostAdapter{
		ExtensionID:    "demo-ext",
		InstallFromURL: h.installFromURL,
		Start:          h.start,
		Stop:           h.stop,
		SetActiveTask:  h.setActiveTask,
		InstalledDir: func(workDir, extID string) string {
			return filepath.Join(workDir, "extensions", extID)
		},
	}
}

func (h *mockExtensionHost) setActiveTask(_, extID string, active bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.activeTasks[extID] = active
	return nil
}

func (h *mockExtensionHost) start(workDir, extID string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	raw, err := os.ReadFile(filepath.Join(workDir, "extensions", extID, "manifest.json"))
	if err != nil {
		return "", err
	}
	var m struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", err
	}
	h.running[extID] = m.Version
	return m.Version, nil
}

func (h *mockExtensionHost) stop(_, extID string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.running, extID)
	return nil
}

func (h *mockExtensionHost) installFromURL(workDir, extID, zipURL, checksumsURL, _ string) error {
	h.mu.Lock()
	busy := h.activeTasks[extID]
	h.mu.Unlock()
	if busy && !h.ignoreActiveTask {
		return errors.New("extension has active task; deferring update")
	}

	client := &http.Client{Timeout: mockHostHTTPTimeout}
	zipBytes, err := httpFetchBytes(client, zipURL)
	if err != nil {
		return err
	}
	sumsBytes, err := httpFetchBytes(client, checksumsURL)
	if err != nil {
		return err
	}
	if err := verifyChecksumLine(string(sumsBytes), filepath.Base(zipURL), zipBytes); err != nil {
		return err
	}

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		if h.allowCorrupt {
			return nil
		}
		return fmt.Errorf("corrupt zip: %w", err)
	}

	stageDir, err := os.MkdirTemp(workDir, ".ext-stage-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stageDir) }()

	for _, f := range zr.File {
		if err := h.extractEntry(stageDir, f); err != nil {
			return err
		}
	}

	if err := h.validateStagedManifest(stageDir, extID); err != nil {
		return err
	}

	targetDir := filepath.Join(workDir, "extensions", extID)
	if err := os.MkdirAll(filepath.Dir(targetDir), 0o755); err != nil {
		return err
	}
	_ = os.RemoveAll(targetDir)
	return os.Rename(stageDir, targetDir)
}

func (h *mockExtensionHost) extractEntry(stageDir string, f *zip.File) error {
	cleanDest := filepath.Clean(filepath.Join(stageDir, filepath.FromSlash(f.Name)))
	rel, err := filepath.Rel(stageDir, cleanDest)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(f.Name) {
		if !h.allowZipSlip {
			return fmt.Errorf("zip-slip blocked: %s", f.Name)
		}
	}
	if err := os.MkdirAll(filepath.Dir(cleanDest), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(rc)
	if err != nil {
		return err
	}
	return os.WriteFile(cleanDest, data, 0o644)
}

func (h *mockExtensionHost) validateStagedManifest(stageDir, wantID string) error {
	raw, err := os.ReadFile(filepath.Join(stageDir, "manifest.json"))
	if err != nil {
		if h.allowMissingManif {
			return nil
		}
		return fmt.Errorf("missing manifest.json: %w", err)
	}
	var m struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	if m.ID != wantID && !h.allowIDMismatch {
		return fmt.Errorf("manifest id mismatch: got=%q want=%q", m.ID, wantID)
	}
	return nil
}

func httpFetchBytes(client *http.Client, url string) ([]byte, error) {
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http status %d for %s", resp.StatusCode, url)
	}
	return io.ReadAll(resp.Body)
}

func verifyChecksumLine(sumsText, name string, payload []byte) error {
	sum := sha256.Sum256(payload)
	got := hex.EncodeToString(sum[:])
	for _, line := range strings.Split(strings.ReplaceAll(sumsText, "\r\n", "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			if strings.EqualFold(fields[0], got) {
				return nil
			}
			return fmt.Errorf("checksum mismatch for %s", name)
		}
	}
	return fmt.Errorf("missing checksum entry for %s", name)
}

func TestVerifyExtensionLifecyclePositive(t *testing.T) {
	host := newMockExtensionHost()
	if err := VerifyExtensionLifecycle(host.adapter()); err != nil {
		t.Fatalf("compliant extension host should pass VerifyExtensionLifecycle, got: %v", err)
	}
}

func TestVerifyExtensionLifecycleNegativeProofs(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*mockExtensionHost)
	}{
		{"accepts corrupt zip", func(h *mockExtensionHost) { h.allowCorrupt = true }},
		{"accepts missing manifest", func(h *mockExtensionHost) { h.allowMissingManif = true }},
		{"accepts manifest ID mismatch", func(h *mockExtensionHost) { h.allowIDMismatch = true }},
		{"vulnerable to zip-slip traversal", func(h *mockExtensionHost) { h.allowZipSlip = true }},
		{"overwrites live files during active task", func(h *mockExtensionHost) { h.ignoreActiveTask = true }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host := newMockExtensionHost()
			tc.mutate(host)
			if err := VerifyExtensionLifecycle(host.adapter()); err == nil {
				t.Fatalf("expected buggy host (%s) to fail VerifyExtensionLifecycle", tc.name)
			}
		})
	}
}
