package contractkit

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"eucli-test-base-devtools/common/toolutil"
)

// ExtensionHostAdapter bridges an extension installer and lifecycle manager for verification.
type ExtensionHostAdapter struct {
	ExtensionID    string
	InstallFromURL func(workDir, extID, zipURL, checksumsURL, catalogURL string) error
	Start          func(workDir, extID string) (version string, err error)
	Stop           func(workDir, extID string) error
	SetActiveTask  func(workDir, extID string, active bool) error
	InstalledDir   func(workDir, extID string) string
}

type extensionFixtures struct {
	packages    map[string][]byte
	checksums   []byte
	catalogJSON []byte
}

// VerifyExtensionLifecycle spins up a local HTTP package server and verifies:
//  1. Cold install v1.0.0 -> start/stop;
//  2. Upgrade v1.0.0 -> v2.0.0 -> start/stop;
//  3. Active-task update guard (live files untouched while busy);
//  4. Rejection of all 4 malformed packages (corrupt ZIP, missing manifest, ID mismatch, Zip-Slip)
//     with installed v2.0.0 files remaining byte-for-byte identical and zero escaped files.
func VerifyExtensionLifecycle(adapter ExtensionHostAdapter) error {
	if err := validateExtensionAdapter(&adapter); err != nil {
		return err
	}

	outerTemp, err := os.MkdirTemp("", "contractkit-ext-*")
	if err != nil {
		return fmt.Errorf("创建扩展验收隔离目录失败: %w", err)
	}
	defer func() { _ = toolutil.RemoveAllWithRetry(outerTemp) }()

	// Nest host workDir two levels inside outerTemp so any Zip-Slip ../../escape.txt stays safely sandboxed.
	workDir := filepath.Join(outerTemp, "sandbox", "host")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return err
	}

	fixtures, err := buildExtensionFixtures(adapter.ExtensionID)
	if err != nil {
		return err
	}
	srv := startExtensionTestServer(fixtures)
	defer srv.Close()

	sumsURL := srv.URL + "/SHA256SUMS.txt"
	catalogURL := srv.URL + "/catalog.json"

	if err := verifyInstallAndRestart(adapter, workDir, srv.URL+"/packages/ext-v1.0.0.zip", sumsURL, catalogURL, "1.0.0"); err != nil {
		return fmt.Errorf("冷安装 v1.0.0 阶段失败: %w", err)
	}
	if err := verifyInstallAndRestart(adapter, workDir, srv.URL+"/packages/ext-v2.0.0.zip", sumsURL, catalogURL, "2.0.0"); err != nil {
		return fmt.Errorf("覆盖升级 v2.0.0 阶段失败: %w", err)
	}

	installedDir := adapter.InstalledDir(workDir, adapter.ExtensionID)
	v2FP, err := toolutil.DirFingerprint(installedDir)
	if err != nil {
		return fmt.Errorf("采集 v2.0.0 已安装目录指纹失败: %w", err)
	}
	if len(v2FP) == 0 {
		return fmt.Errorf("已安装扩展目录 %q 为空", installedDir)
	}

	if err := verifyActiveTaskGuard(adapter, workDir, installedDir, v2FP, srv.URL+"/packages/ext-v3.0.0.zip", sumsURL, catalogURL); err != nil {
		return err
	}
	return verifyMalformedPackagesRejected(adapter, outerTemp, workDir, installedDir, v2FP, srv.URL, sumsURL, catalogURL)
}

func validateExtensionAdapter(a *ExtensionHostAdapter) error {
	if a.InstallFromURL == nil || a.Start == nil || a.Stop == nil || a.SetActiveTask == nil || a.InstalledDir == nil {
		return errors.New("ExtensionHostAdapter 必须提供 InstallFromURL、Start、Stop、SetActiveTask 与 InstalledDir 回调")
	}
	if strings.TrimSpace(a.ExtensionID) == "" {
		a.ExtensionID = "demo-ext"
	}
	return nil
}

func verifyInstallAndRestart(a ExtensionHostAdapter, workDir, zipURL, sumsURL, catalogURL, wantVersion string) error {
	if err := a.InstallFromURL(workDir, a.ExtensionID, zipURL, sumsURL, catalogURL); err != nil {
		return fmt.Errorf("安装失败: %w", err)
	}
	ver, err := a.Start(workDir, a.ExtensionID)
	if err != nil {
		return fmt.Errorf("启动失败: %w", err)
	}
	if ver != wantVersion {
		_ = a.Stop(workDir, a.ExtensionID)
		return fmt.Errorf("运行版本不符: got=%q want=%q", ver, wantVersion)
	}
	if err := a.Stop(workDir, a.ExtensionID); err != nil {
		return fmt.Errorf("停止失败: %w", err)
	}
	return nil
}

func verifyActiveTaskGuard(a ExtensionHostAdapter, workDir, installedDir string, v2FP map[string]string, v3URL, sumsURL, catalogURL string) error {
	if err := a.SetActiveTask(workDir, a.ExtensionID, true); err != nil {
		return fmt.Errorf("标记活动任务失败: %w", err)
	}
	defer func() { _ = a.SetActiveTask(workDir, a.ExtensionID, false) }()

	if err := a.InstallFromURL(workDir, a.ExtensionID, v3URL, sumsURL, catalogURL); err == nil {
		return errors.New("活动任务运行期间未拦截覆盖更新")
	}
	return assertInstalledUnchanged(installedDir, v2FP, "活动任务拦截后")
}

func verifyMalformedPackagesRejected(
	a ExtensionHostAdapter,
	outerTemp, workDir, installedDir string,
	v2FP map[string]string,
	baseURL, sumsURL, catalogURL string,
) error {
	badCases := []struct {
		label   string
		pkgName string
	}{
		{"损坏截断 ZIP", "corrupt.zip"},
		{"缺失身份清单 ZIP", "missing-manifest.zip"},
		{"清单 ID 不匹配 ZIP", "id-mismatch.zip"},
		{"Zip-Slip 路径穿越 ZIP", "zip-slip.zip"},
	}

	for _, tc := range badCases {
		zipURL := baseURL + "/packages/" + tc.pkgName
		if err := a.InstallFromURL(workDir, a.ExtensionID, zipURL, sumsURL, catalogURL); err == nil {
			return fmt.Errorf("破包未被拦截（%s: %s）", tc.label, tc.pkgName)
		}
		if escaped := findEscapedFile(outerTemp, "escape.txt"); escaped != "" {
			return fmt.Errorf("Zip-Slip 防护失效，检测到越界落盘文件: %s", escaped)
		}
		if err := assertInstalledUnchanged(installedDir, v2FP, "拦截"+tc.label+"后"); err != nil {
			return err
		}
	}
	return nil
}

func assertInstalledUnchanged(installedDir string, expectedFP map[string]string, phase string) error {
	curFP, err := toolutil.DirFingerprint(installedDir)
	if err != nil {
		return fmt.Errorf("%s采集安装目录指纹失败: %w", phase, err)
	}
	if diffs := toolutil.DiffFingerprints(expectedFP, curFP); len(diffs) > 0 {
		return fmt.Errorf("%s已安装 v2.0.0 文件被意外篡改: %s", phase, strings.Join(diffs, "; "))
	}
	return nil
}

func findEscapedFile(root, targetName string) string {
	var found string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if d.Name() == targetName {
			found = p
		}
		return nil
	})
	return found
}

func buildExtensionFixtures(extID string) (extensionFixtures, error) {
	pkgs := make(map[string][]byte)
	var err error

	if pkgs["ext-v1.0.0.zip"], err = buildZipBytes(map[string]string{
		"manifest.json": fmt.Sprintf(`{"id":%q,"version":"1.0.0"}`, extID),
		"payload.txt":   "payload-v1.0.0\n",
	}); err != nil {
		return extensionFixtures{}, err
	}
	if pkgs["ext-v2.0.0.zip"], err = buildZipBytes(map[string]string{
		"manifest.json": fmt.Sprintf(`{"id":%q,"version":"2.0.0"}`, extID),
		"payload.txt":   "payload-v2.0.0\n",
	}); err != nil {
		return extensionFixtures{}, err
	}
	if pkgs["ext-v3.0.0.zip"], err = buildZipBytes(map[string]string{
		"manifest.json": fmt.Sprintf(`{"id":%q,"version":"3.0.0"}`, extID),
		"payload.txt":   "payload-v3.0.0\n",
	}); err != nil {
		return extensionFixtures{}, err
	}

	// 4 malformed packages (all listed in SHA256SUMS.txt so the host must validate archive/manifest semantics).
	pkgs["corrupt.zip"] = []byte("PK\x03\x04truncated-corrupt-zip-payload")
	if pkgs["missing-manifest.zip"], err = buildZipBytes(map[string]string{
		"payload.txt": "orphan-without-manifest\n",
	}); err != nil {
		return extensionFixtures{}, err
	}
	if pkgs["id-mismatch.zip"], err = buildZipBytes(map[string]string{
		"manifest.json": `{"id":"wrong-other-extension","version":"3.0.0"}`,
		"payload.txt":   "wrong-id-payload\n",
	}); err != nil {
		return extensionFixtures{}, err
	}
	if pkgs["zip-slip.zip"], err = buildZipBytes(map[string]string{
		"manifest.json":    fmt.Sprintf(`{"id":%q,"version":"3.0.0"}`, extID),
		"../../escape.txt": "escaped-outside-install-dir\n",
	}); err != nil {
		return extensionFixtures{}, err
	}

	names := make([]string, 0, len(pkgs))
	for name := range pkgs {
		names = append(names, name)
	}
	sort.Strings(names)

	var sums strings.Builder
	for _, name := range names {
		h := sha256.Sum256(pkgs[name])
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(h[:]), name)
	}

	catRaw, err := json.Marshal(map[string]any{
		"extensionId": extID,
		"versions":    []string{"1.0.0", "2.0.0", "3.0.0"},
	})
	if err != nil {
		return extensionFixtures{}, err
	}
	return extensionFixtures{
		packages:    pkgs,
		checksums:   []byte(sums.String()),
		catalogJSON: catRaw,
	}, nil
}

func buildZipBytes(entries map[string]string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, name := range keys {
		w, err := zw.Create(name)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := w.Write([]byte(entries[name])); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func startExtensionTestServer(fix extensionFixtures) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/SHA256SUMS.txt", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(fix.checksums)
	})
	mux.HandleFunc("/catalog.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fix.catalogJSON)
	})
	mux.HandleFunc("/packages/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/packages/")
		payload, ok := fix.packages[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(payload)
	})
	return httptest.NewServer(mux)
}
