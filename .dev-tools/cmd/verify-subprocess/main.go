package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"eucli-test-base-devtools/common/localinst"
	"eucli-test-base-devtools/common/toolutil"
)

const (
	subprocessAtomLabel = "verify-subprocess"

	helperModeEnvVar       = "EUCLI_SUBPROCESS_HELPER_MODE"
	floodBytesEnvVar       = "EUCLI_SUBPROCESS_FLOOD_BYTES"
	floodLinesEnvVar       = "EUCLI_SUBPROCESS_FLOOD_LINES"
	parentReadyFileEnvVar  = "EUCLI_SUBPROCESS_PARENT_READY_FILE"
	grandchildPortEnvVar   = "EUCLI_SUBPROCESS_GRANDCHILD_PORT_FILE"
	grandchildLockEnvVar   = "EUCLI_SUBPROCESS_GRANDCHILD_LOCK_FILE"
	defaultMaxOutputBytes  = 4096
	defaultMaxLinesPerSec  = 50
	defaultMaxTotalLines   = 120
	defaultFloodLinesCount = 3000
	floodMultiplier        = 8
	floodChunkBytes        = 4096
	truncationOverheadCap  = 512

	subprocessScenarioTimeout = 20 * time.Second
	subprocessReadyTimeout    = 10 * time.Second
	subprocessShutdownBudget  = 6 * time.Second
	subprocessPollInterval    = 40 * time.Millisecond
)

type subprocessOptions struct {
	root           string
	maxOutputBytes int
	maxLinesPerSec int
	maxTotalLines  int
	asJSON         bool
}

type scenarioResult struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Details string `json:"details,omitempty"`
	Error   string `json:"error,omitempty"`
}

type verifyReport struct {
	Passed    bool             `json:"passed"`
	Scenarios []scenarioResult `json:"scenarios"`
	Error     string           `json:"error,omitempty"`
}

func main() {
	if mode := os.Getenv(helperModeEnvVar); mode != "" {
		os.Exit(runHelperMode(mode, os.Stdout, os.Stderr))
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	opts, exitCode, done := parseSubprocessFlags(args, stdout, stderr)
	if done {
		return exitCode
	}

	absRoot, err := toolutil.CanonicalPath(opts.root)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[%s] %v\n", subprocessAtomLabel, err)
		return 2
	}
	selfBin, err := os.Executable()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[%s] 无法解析自身可执行路径: %v\n", subprocessAtomLabel, err)
		return 1
	}

	_, hasGit := os.Stat(filepath.Join(absRoot, ".git"))
	sess, err := localinst.NewSession(localinst.SessionOptions{
		Prefix:   subprocessAtomLabel,
		RepoRoot: absRoot,
		SkipGit:  hasGit != nil,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[%s] 创建隔离会话失败: %v\n", subprocessAtomLabel, err)
		return 1
	}
	defer func() { _ = sess.Close() }()

	checks := []struct {
		name string
		fn   func(*localinst.Session, string, subprocessOptions) (string, error)
	}{
		{"output-volume-truncation", verifyOutputVolumeTruncation},
		{"line-rate-cap", verifyLineRateCap},
		{"process-tree-cascading-termination", verifyProcessTreeTermination},
	}

	rep := verifyReport{Passed: true, Scenarios: make([]scenarioResult, 0, len(checks))}
	for _, chk := range checks {
		details, cerr := chk.fn(sess, selfBin, opts)
		sr := scenarioResult{Name: chk.name, Passed: cerr == nil, Details: details}
		if cerr != nil {
			sr.Error = cerr.Error()
			rep.Passed = false
			sess.MarkFailed()
		}
		rep.Scenarios = append(rep.Scenarios, sr)
	}

	if err := sess.VerifyZeroPollution(); err != nil {
		rep.Passed = false
		rep.Error = err.Error()
		sess.MarkFailed()
	}

	emitSubprocessReport(rep, opts.asJSON, stdout, stderr)
	if !rep.Passed {
		return 1
	}
	return 0
}

func parseSubprocessFlags(args []string, stdout, stderr io.Writer) (subprocessOptions, int, bool) {
	fs := flag.NewFlagSet(subprocessAtomLabel, flag.ContinueOnError)
	fs.SetOutput(stderr)

	var opts subprocessOptions
	fs.StringVar(&opts.root, "root", ".", "目标仓库根目录")
	fs.IntVar(&opts.maxOutputBytes, "max-output-bytes", defaultMaxOutputBytes, "输出截断场景的最大保留字节数")
	fs.IntVar(&opts.maxLinesPerSec, "max-lines-per-sec", defaultMaxLinesPerSec, "高频行流场景的每秒最大放行行数")
	fs.IntVar(&opts.maxTotalLines, "max-total-lines", defaultMaxTotalLines, "高频行流场景的总最大放行行数")
	fs.BoolVar(&opts.asJSON, "json", false, "以结构化 JSON 输出三场景验收报告")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stdout, "用法: %s [选项]\n\n跨平台实机验收子进程三大保护契约：输出量受控截断、高频行级限流防阻塞、取消后孙进程树彻底清零与端口/锁文件释放。\n", subprocessAtomLabel)
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return subprocessOptions{}, 0, true
		}
		return subprocessOptions{}, 2, true
	}
	if opts.maxOutputBytes <= 0 || opts.maxLinesPerSec <= 0 || opts.maxTotalLines <= 0 {
		_, _ = fmt.Fprintf(stderr, "[%s] --max-output-bytes、--max-lines-per-sec 与 --max-total-lines 均须为正整数\n", subprocessAtomLabel)
		return subprocessOptions{}, 2, true
	}
	return opts, 0, false
}

func verifyOutputVolumeTruncation(sess *localinst.Session, selfBin string, opts subprocessOptions) (string, error) {
	floodBytes := opts.maxOutputBytes * floodMultiplier
	ctx, cancel := context.WithTimeout(context.Background(), subprocessScenarioTimeout)
	defer cancel()

	mp, err := localinst.StartManagedProcess(ctx, localinst.ManagedProcessOptions{
		Command: selfBin,
		WorkDir: sess.EmptyCWD,
		Env: sess.IsolatedEnv(map[string]string{
			helperModeEnvVar: "flood-bytes",
			floodBytesEnvVar: strconv.Itoa(floodBytes),
		}),
		MaxOutputBytes: opts.maxOutputBytes,
	})
	if err != nil {
		return "", err
	}
	defer func() { _ = mp.TerminateTree(localinst.DefaultShutdownGraceTimeout) }()

	if err := mp.Wait(); err != nil {
		return "", fmt.Errorf("高输出子进程异常退出: %w", err)
	}
	captured := mp.Output()
	if !mp.OutputTruncated() || !strings.Contains(captured, "truncated") {
		return "", fmt.Errorf("未检测到受控截断标记 (truncated=%v, len=%d)", mp.OutputTruncated(), len(captured))
	}
	if len(captured) > opts.maxOutputBytes+truncationOverheadCap {
		return "", fmt.Errorf("截断后保留长度超限: got=%d limit=%d", len(captured), opts.maxOutputBytes+truncationOverheadCap)
	}
	if mp.OutputTotalBytes() < int64(floodBytes) {
		return "", fmt.Errorf("未观测到完整子进程输出流量: seen=%d want>=%d", mp.OutputTotalBytes(), floodBytes)
	}
	return fmt.Sprintf("seen=%dB kept=%dB truncated=true", mp.OutputTotalBytes(), len(captured)), nil
}

func verifyLineRateCap(sess *localinst.Session, selfBin string, opts subprocessOptions) (string, error) {
	floodLines := defaultFloodLinesCount
	if floodLines < opts.maxTotalLines*5 {
		floodLines = opts.maxTotalLines * 5
	}
	lineWriter := newRateLimitedLineWriter(opts.maxLinesPerSec, opts.maxTotalLines)

	ctx, cancel := context.WithTimeout(context.Background(), subprocessScenarioTimeout)
	defer cancel()

	mp, err := localinst.StartManagedProcess(ctx, localinst.ManagedProcessOptions{
		Command: selfBin,
		WorkDir: sess.EmptyCWD,
		Env: sess.IsolatedEnv(map[string]string{
			helperModeEnvVar: "flood-lines",
			floodLinesEnvVar: strconv.Itoa(floodLines),
		}),
		Stdout:         lineWriter,
		MaxOutputBytes: opts.maxOutputBytes,
	})
	if err != nil {
		return "", err
	}
	defer func() { _ = mp.TerminateTree(localinst.DefaultShutdownGraceTimeout) }()

	if err := mp.Wait(); err != nil {
		return "", fmt.Errorf("高频行流子进程异常退出: %w", err)
	}
	lineWriter.Flush()

	total, kept, dropped := lineWriter.Stats()
	if total != floodLines {
		return "", fmt.Errorf("高频行流未完整排空管道: total=%d want=%d", total, floodLines)
	}
	if kept <= 0 || kept > opts.maxTotalLines {
		return "", fmt.Errorf("行级限流上限未生效: kept=%d maxTotal=%d", kept, opts.maxTotalLines)
	}
	if dropped <= 0 || kept+dropped != total {
		return "", fmt.Errorf("行级限流丢弃计数异常: total=%d kept=%d dropped=%d", total, kept, dropped)
	}
	return fmt.Sprintf("total=%d kept=%d dropped=%d", total, kept, dropped), nil
}

func verifyProcessTreeTermination(sess *localinst.Session, selfBin string, _ subprocessOptions) (string, error) {
	parentReadyFile := filepath.Join(sess.TempDir, "parent.ready")
	gcPortFile := filepath.Join(sess.TempDir, "grandchild.port")
	gcLockFile := filepath.Join(sess.TempDir, "grandchild.lock")

	ctx, cancel := context.WithTimeout(context.Background(), subprocessScenarioTimeout)
	defer cancel()

	mp, err := localinst.StartManagedProcess(ctx, localinst.ManagedProcessOptions{
		Command: selfBin,
		WorkDir: sess.EmptyCWD,
		Env: sess.IsolatedEnv(map[string]string{
			helperModeEnvVar:      "spawn-grandchild",
			parentReadyFileEnvVar: parentReadyFile,
			grandchildPortEnvVar:  gcPortFile,
			grandchildLockEnvVar:  gcLockFile,
		}),
	})
	if err != nil {
		return "", err
	}
	defer func() { _ = mp.TerminateTree(localinst.DefaultShutdownGraceTimeout) }()

	if _, err := waitFileText(parentReadyFile, subprocessReadyTimeout); err != nil {
		return "", fmt.Errorf("父辅助进程未就绪: %w", err)
	}
	portText, err := waitFileText(gcPortFile, subprocessReadyTimeout)
	if err != nil {
		return "", fmt.Errorf("孙进程未写入监听端口: %w (out=%q)", err, strings.TrimSpace(mp.Output()))
	}
	gcPort, err := strconv.Atoi(portText)
	if err != nil || gcPort <= 0 {
		return "", fmt.Errorf("孙进程端口文本非法: %q", portText)
	}
	if !localinst.IsPortListening(gcPort) {
		return "", fmt.Errorf("孙进程端口 %d 未处于监听状态", gcPort)
	}
	if _, err := os.Stat(gcLockFile); err != nil {
		return "", fmt.Errorf("孙进程锁文件未创建: %w", err)
	}

	// Cancel parent context to trigger cascading OS process-tree termination.
	cancel()
	if err := waitManagedExit(mp, subprocessShutdownBudget); err != nil {
		return "", err
	}
	if err := localinst.WaitPortClosed(gcPort, subprocessShutdownBudget); err != nil {
		return "", fmt.Errorf("取消后孙进程逃逸（端口 %d 仍处于监听）: %w", gcPort, err)
	}
	if err := verifyPortImmediatelyRebindable(gcPort, subprocessShutdownBudget); err != nil {
		return "", err
	}
	if err := toolutil.RemoveAllWithRetry(gcLockFile); err != nil {
		return "", fmt.Errorf("取消后孙进程锁文件仍被占用无法删除: %w", err)
	}
	return fmt.Sprintf("grandchild_port=%d released=true rebindable=true lock_released=true", gcPort), nil
}

func waitManagedExit(mp *localinst.ManagedProcess, timeout time.Duration) error {
	done := make(chan struct{})
	go func() {
		_ = mp.Wait()
		close(done)
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return nil
	case <-timer.C:
		return &toolutil.TimeoutError{Phase: "wait-parent-exit", Threshold: timeout, Elapsed: timeout}
	}
}

func verifyPortImmediatelyRebindable(port int, budget time.Duration) error {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	deadline := time.Now().Add(budget)
	var lastErr error
	for {
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			_ = ln.Close()
			return nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return fmt.Errorf("孙进程端口 %d 未能立即重新绑定: %w", port, lastErr)
		}
		_ = toolutil.WaitContext(context.Background(), subprocessPollInterval)
	}
}

func waitFileText(path string, timeout time.Duration) (string, error) {
	start := time.Now()
	deadline := start.Add(timeout)
	for {
		raw, err := os.ReadFile(path)
		if err == nil {
			if txt := strings.TrimSpace(string(raw)); txt != "" {
				return txt, nil
			}
		}
		if time.Now().After(deadline) {
			return "", &toolutil.TimeoutError{
				Phase:     "wait-file:" + filepath.Base(path),
				Threshold: timeout,
				Elapsed:   time.Since(start),
			}
		}
		_ = toolutil.WaitContext(context.Background(), subprocessPollInterval)
	}
}

// rateLimitedLineWriter drains all incoming bytes without ever blocking the child pipe,
// while capping retained lines via localinst.LineRateLimiter.
type rateLimitedLineWriter struct {
	mu      sync.Mutex
	limiter *localinst.LineRateLimiter
	partial []byte
	total   int
	kept    int
}

func newRateLimitedLineWriter(maxPerSec, maxTotal int) *rateLimitedLineWriter {
	return &rateLimitedLineWriter{
		limiter: localinst.NewLineRateLimiter(maxPerSec, maxTotal),
	}
}

func (w *rateLimitedLineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.partial = append(w.partial, p...)
	for {
		idx := bytes.IndexByte(w.partial, '\n')
		if idx < 0 {
			break
		}
		w.recordLine()
		w.partial = w.partial[idx+1:]
	}
	return len(p), nil
}

func (w *rateLimitedLineWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.partial) > 0 {
		w.recordLine()
		w.partial = nil
	}
}

func (w *rateLimitedLineWriter) recordLine() {
	w.total++
	if w.limiter.AllowLine() {
		w.kept++
	}
}

func (w *rateLimitedLineWriter) Stats() (total, kept, dropped int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.total, w.kept, w.limiter.Dropped()
}

func emitSubprocessReport(rep verifyReport, asJSON bool, stdout, stderr io.Writer) {
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		return
	}
	for _, sc := range rep.Scenarios {
		if sc.Passed {
			_, _ = fmt.Fprintf(stdout, "[%s] OK (%s): %s\n", subprocessAtomLabel, sc.Name, sc.Details)
		} else {
			_, _ = fmt.Fprintf(stderr, "[%s] FAIL (%s): %s\n", subprocessAtomLabel, sc.Name, sc.Error)
		}
	}
	if rep.Error != "" {
		_, _ = fmt.Fprintf(stderr, "[%s] FAIL (zero-pollution): %s\n", subprocessAtomLabel, rep.Error)
	}
	if rep.Passed {
		_, _ = fmt.Fprintf(stdout, "[%s] PASS (all %d subprocess protection scenarios verified)\n", subprocessAtomLabel, len(rep.Scenarios))
	}
}

func runHelperMode(mode string, stdout, stderr io.Writer) int {
	switch mode {
	case "flood-bytes":
		return helperFloodBytes(stdout)
	case "flood-lines":
		return helperFloodLines(stdout)
	case "spawn-grandchild":
		return helperSpawnGrandchild(stderr)
	case "stubborn-grandchild":
		return helperStubbornGrandchild(stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "unknown helper mode: %q\n", mode)
		return 2
	}
}

func helperFloodBytes(stdout io.Writer) int {
	total, err := strconv.Atoi(os.Getenv(floodBytesEnvVar))
	if err != nil || total <= 0 {
		return 2
	}
	chunk := bytes.Repeat([]byte("X"), floodChunkBytes)
	rem := total
	for rem > 0 {
		n := len(chunk)
		if rem < n {
			n = rem
		}
		if _, werr := stdout.Write(chunk[:n]); werr != nil {
			return 1
		}
		rem -= n
	}
	return 0
}

func helperFloodLines(stdout io.Writer) int {
	count, err := strconv.Atoi(os.Getenv(floodLinesEnvVar))
	if err != nil || count <= 0 {
		return 2
	}
	bw := bufio.NewWriter(stdout)
	for i := 1; i <= count; i++ {
		if _, werr := fmt.Fprintf(bw, "burst-event-%06d\n", i); werr != nil {
			return 1
		}
	}
	if err := bw.Flush(); err != nil {
		return 1
	}
	return 0
}

func helperSpawnGrandchild(stderr io.Writer) int {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt)
	exe, err := os.Executable()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "resolve executable: %v\n", err)
		return 3
	}
	child := exec.Command(exe)
	child.Stderr = stderr
	child.Env = toolutil.MergeEnv(os.Environ(), map[string]string{
		helperModeEnvVar: "stubborn-grandchild",
	}, nil)
	if err := child.Start(); err != nil {
		_, _ = fmt.Fprintf(stderr, "start grandchild: %v\n", err)
		return 4
	}
	if readyPath := os.Getenv(parentReadyFileEnvVar); readyPath != "" {
		if err := toolutil.AtomicWriteFile(readyPath, []byte("ready"), 0o644); err != nil {
			_, _ = fmt.Fprintf(stderr, "write parent ready: %v\n", err)
			return 5
		}
	}
	for range sigCh {
		// Deliberately ignore SIGINT until OS process-tree termination kills the process.
	}
	return 0
}

func helperStubbornGrandchild(stderr io.Writer) int {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt)
	lockPath := os.Getenv(grandchildLockEnvVar)
	portPath := os.Getenv(grandchildPortEnvVar)
	if lockPath == "" || portPath == "" {
		return 2
	}
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR|os.O_EXCL, 0o600)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "acquire lockfile: %v\n", err)
		return 6
	}
	defer func() { _ = lockFile.Close() }()
	_, _ = fmt.Fprintf(lockFile, "%d\n", os.Getpid())
	_ = lockFile.Sync()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "listen tcp: %v\n", err)
		return 7
	}
	defer func() { _ = ln.Close() }()

	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return 8
	}
	if err := toolutil.AtomicWriteFile(portPath, []byte(strconv.Itoa(tcpAddr.Port)), 0o644); err != nil {
		_, _ = fmt.Fprintf(stderr, "write port file: %v\n", err)
		return 9
	}
	for range sigCh {
		// Deliberately ignore SIGINT until OS process-tree termination kills the process.
	}
	return 0
}
