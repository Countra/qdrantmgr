package qdrantmgr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/CountRa/qdrantmgr/internal/logtail"
	"github.com/CountRa/qdrantmgr/internal/proc"
	"github.com/CountRa/qdrantmgr/internal/runtimecfg"
)

const defaultLogTailSize = 64 * 1024

type processState struct {
	cmd           *exec.Cmd
	waitDone      chan struct{}
	waitErr       error
	stopRequested bool
}

// StartupError 用于返回启动阶段更完整的错误上下文。
type StartupError struct {
	Err      error
	LogTail  string
	ExitErr  error
	HTTPAddr string
}

func (e *StartupError) Error() string {
	parts := []string{fmt.Sprintf("启动 qdrant 失败: %v", e.Err)}
	if e.ExitErr != nil {
		parts = append(parts, fmt.Sprintf("进程退出: %v", e.ExitErr))
	}
	if e.HTTPAddr != "" {
		parts = append(parts, fmt.Sprintf("就绪探针: %s/readyz", e.HTTPAddr))
	}
	if e.LogTail != "" {
		parts = append(parts, "最近日志:\n"+e.LogTail)
	}
	return joinNonEmpty(parts)
}

func (e *StartupError) Unwrap() error {
	return e.Err
}

// Manager 负责本地 Qdrant 进程的完整生命周期。
type Manager struct {
	mu          sync.Mutex
	opts        normalizedOptions
	state       *processState
	storageMode StorageMode
	logTail     *logtail.Buffer
}

func (m *Manager) logger() Logger {
	if m == nil {
		return nopLogger{}
	}
	return ensureLogger(m.opts.Logger)
}

func (m *Manager) logArgs(args ...any) []any {
	return append([]any{"component", "qdrantmgr"}, args...)
}

// NewManager 创建一个尚未启动的进程管理器。
func NewManager(opts Options) (*Manager, error) {
	normalized, err := normalizeOptions(opts)
	if err != nil {
		return nil, err
	}
	return &Manager{
		opts:    normalized,
		logTail: logtail.New(defaultLogTailSize),
	}, nil
}

// Start 启动本地 Qdrant，并等待 HTTP /readyz 可用。
func (m *Manager) Start(ctx context.Context) error {
	m.mu.Lock()
	if m.state != nil {
		m.mu.Unlock()
		return ErrAlreadyStarted
	}
	m.mu.Unlock()

	if err := m.prepareRuntime(); err != nil {
		return err
	}

	storageMode, err := detectStorageMode(m.opts.DataDir, m.opts.SnapshotsDir, m.opts.ConfigDir)
	if err != nil {
		return err
	}

	baseOpts := m.opts
	for attempt := 0; attempt <= maxPortConflictRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("启动 Qdrant 前上下文已结束: %w", err)
		}
		if err := m.prepareAttemptPorts(baseOpts, attempt); err != nil {
			return err
		}
		if err := m.ensurePortsAvailable(); err != nil {
			portErr := fmt.Errorf("检查 Qdrant 端口可用性失败: %w", err)
			if attempt < maxPortConflictRetries {
				m.logger().Warn("检测到端口不可用，准备切换端口重试", m.logArgs(
					"retry", attempt+1,
					"max_retries", maxPortConflictRetries,
					"http_addr", m.Endpoint().HTTPAddr(),
					"grpc_addr", m.Endpoint().GRPCAddr(),
					"error", portErr,
				)...)
				continue
			}
			return portErr
		}
		if err := m.writeConfigFile(); err != nil {
			return err
		}

		m.logTail.Reset()
		m.logger().Info("开始启动本地 Qdrant", m.logArgs(
			"binary_path", m.opts.BinaryPath,
			"work_dir", m.opts.WorkDir,
			"data_dir", m.opts.DataDir,
			"snapshots_dir", m.opts.SnapshotsDir,
			"config_path", m.opts.ConfigPath,
			"http_addr", m.Endpoint().HTTPAddr(),
			"grpc_addr", m.Endpoint().GRPCAddr(),
			"storage_mode", storageMode,
			"disable_telemetry", m.opts.DisableTelemetry,
			"retry", attempt,
		)...)

		cmd := exec.Command(m.opts.BinaryPath, "--config-path", m.opts.ConfigPath)
		cmd.Dir = m.opts.WorkDir
		cmd.SysProcAttr = proc.NewSysProcAttr()

		var writers []io.Writer
		writers = append(writers, m.logTail)
		if m.opts.LogWriter != nil {
			writers = append(writers, m.opts.LogWriter)
		}
		cmd.Stdout = io.MultiWriter(writers...)
		cmd.Stderr = io.MultiWriter(writers...)

		state := &processState{
			cmd:      cmd,
			waitDone: make(chan struct{}),
		}

		m.mu.Lock()
		m.state = state
		m.storageMode = storageMode
		m.mu.Unlock()

		if err := cmd.Start(); err != nil {
			m.clearState(state)
			return fmt.Errorf("启动 qdrant 进程失败: %w", err)
		}

		m.logger().Info("Qdrant 进程已启动", m.logArgs(
			"pid", cmd.Process.Pid,
			"http_addr", m.Endpoint().HTTPAddr(),
			"grpc_addr", m.Endpoint().GRPCAddr(),
			"retry", attempt,
		)...)

		go m.waitProcess(state)

		startupCtx, cancel := context.WithTimeout(ctx, m.opts.StartupTimeout)
		err = m.waitReady(startupCtx, state)
		cancel()
		if err == nil {
			m.logger().Info("Qdrant 就绪检查通过", m.logArgs(
				"pid", cmd.Process.Pid,
				"http_addr", m.Endpoint().HTTPAddr(),
				"grpc_addr", m.Endpoint().GRPCAddr(),
				"storage_mode", storageMode,
				"retry", attempt,
			)...)
			return nil
		}

		_ = m.stopProcess(context.Background(), state)
		logTail := m.logTail.String()
		exitErr := state.waitErr
		startupErr := &StartupError{
			Err:      err,
			LogTail:  logTail,
			ExitErr:  exitErr,
			HTTPAddr: m.Endpoint().HTTPAddr(),
		}
		m.clearState(state)
		return startupErr
	}

	return fmt.Errorf("Qdrant 启动重试超过 %d 次", maxPortConflictRetries)
}

// Stop 优雅关闭当前进程；超时后会强制结束。
func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	state := m.state
	m.mu.Unlock()
	if state == nil {
		return nil
	}

	m.logger().Info("开始停止 Qdrant 进程", m.logArgs(
		"pid", state.cmd.Process.Pid,
		"http_addr", m.Endpoint().HTTPAddr(),
		"grpc_addr", m.Endpoint().GRPCAddr(),
	)...)

	err := m.stopProcess(ctx, state)

	m.mu.Lock()
	if m.state == state {
		m.state = nil
	}
	m.mu.Unlock()

	if err != nil {
		m.logger().Error("停止 Qdrant 进程失败", m.logArgs("pid", state.cmd.Process.Pid, "error", err)...)
	} else {
		m.logger().Info("Qdrant 进程已停止", m.logArgs("pid", state.cmd.Process.Pid)...)
	}

	return err
}

// Wait 阻塞等待当前进程退出。
func (m *Manager) Wait() error {
	m.mu.Lock()
	state := m.state
	m.mu.Unlock()
	if state == nil {
		return ErrNotStarted
	}

	<-state.waitDone
	m.mu.Lock()
	stopRequested := state.stopRequested
	waitErr := state.waitErr
	m.mu.Unlock()
	if stopRequested {
		return nil
	}
	return waitErr
}

// Endpoint 返回当前服务地址。
func (m *Manager) Endpoint() Endpoint {
	return Endpoint{
		Host:     m.opts.ConnectHost,
		HTTPPort: m.opts.HTTPPort,
		GRPCPort: m.opts.GRPCPort,
	}
}

// PID 返回当前进程 ID；未启动时返回 0。
func (m *Manager) PID() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == nil || m.state.cmd == nil || m.state.cmd.Process == nil {
		return 0
	}
	return m.state.cmd.Process.Pid
}

// Logs 返回最近一次启动阶段的日志尾部。
func (m *Manager) Logs() string {
	if m == nil || m.logTail == nil {
		return ""
	}
	return m.logTail.String()
}

// StorageMode 返回本次打开的数据目录模式。
func (m *Manager) StorageMode() StorageMode {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.storageMode
}

func (m *Manager) clearState(state *processState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == state {
		m.state = nil
	}
}

func (m *Manager) prepareAttemptPorts(base normalizedOptions, attempt int) error {
	httpPort, grpcPort, err := nextAttemptPorts(base, attempt)
	if err != nil {
		return fmt.Errorf("计算第 %d 次启动尝试端口失败: %w", attempt, err)
	}

	m.mu.Lock()
	m.opts.HTTPPort = httpPort
	m.opts.GRPCPort = grpcPort
	m.mu.Unlock()
	return nil
}

func (m *Manager) prepareRuntime() error {
	if _, err := os.Stat(m.opts.BinaryPath); err != nil {
		return fmt.Errorf("检查 qdrant 可执行文件失败: %w", err)
	}
	if err := ensureDir(m.opts.DataDir); err != nil {
		return err
	}
	if err := ensureDir(m.opts.SnapshotsDir); err != nil {
		return err
	}
	if err := ensureDir(m.opts.ConfigDir); err != nil {
		return err
	}
	return nil
}

func (m *Manager) ensurePortsAvailable() error {
	if err := ensurePortAvailable(m.opts.Host, m.opts.HTTPPort); err != nil {
		return fmt.Errorf("HTTP 端口 %d 不可用: %w", m.opts.HTTPPort, err)
	}
	if err := ensurePortAvailable(m.opts.Host, m.opts.GRPCPort); err != nil {
		return fmt.Errorf("gRPC 端口 %d 不可用: %w", m.opts.GRPCPort, err)
	}
	return nil
}

func ensurePortAvailable(host string, port int) error {
	ln, err := net.Listen("tcp", net.JoinHostPort(host, fmt.Sprintf("%d", port)))
	if err != nil {
		return err
	}
	defer ln.Close()
	return nil
}

func (m *Manager) writeConfigFile() error {
	content := runtimecfg.RenderQdrantYAML(
		m.opts.DataDir,
		m.opts.SnapshotsDir,
		m.opts.Host,
		m.opts.HTTPPort,
		m.opts.GRPCPort,
		m.opts.DisableTelemetry,
	)
	if err := os.WriteFile(m.opts.ConfigPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("写入配置文件失败: %w", err)
	}
	m.logger().Info("已写入 Qdrant 运行时配置", m.logArgs(
		"config_path", m.opts.ConfigPath,
		"data_dir", m.opts.DataDir,
		"snapshots_dir", m.opts.SnapshotsDir,
	)...)
	return nil
}

func (m *Manager) waitReady(ctx context.Context, state *processState) error {
	httpClient := &http.Client{Timeout: 1500 * time.Millisecond}
	url := fmt.Sprintf("%s/readyz", m.Endpoint().HTTPAddr())

	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("等待 qdrant 就绪超时: %w", err)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return fmt.Errorf("创建就绪探针请求失败: %w", err)
		}
		resp, err := httpClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return nil
			}
		}

		select {
		case <-state.waitDone:
			if state.waitErr == nil {
				return errors.New("qdrant 在就绪前已退出")
			}
			return fmt.Errorf("qdrant 在就绪前退出: %w", state.waitErr)
		case <-ctx.Done():
			return fmt.Errorf("等待 qdrant 就绪失败: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func (m *Manager) waitProcess(state *processState) {
	err := state.cmd.Wait()

	m.mu.Lock()
	state.waitErr = err
	close(state.waitDone)
	if m.state == state && !state.stopRequested {
		m.state = nil
	}
	m.mu.Unlock()

	if err != nil {
		m.logger().Error("Qdrant 进程退出", m.logArgs("pid", state.cmd.Process.Pid, "stop_requested", state.stopRequested, "error", err)...)
	} else {
		m.logger().Info("Qdrant 进程正常退出", m.logArgs("pid", state.cmd.Process.Pid, "stop_requested", state.stopRequested)...)
	}
}

func (m *Manager) stopProcess(ctx context.Context, state *processState) error {
	if state == nil || state.cmd == nil || state.cmd.Process == nil {
		return nil
	}

	select {
	case <-state.waitDone:
		return state.waitErr
	default:
	}

	m.mu.Lock()
	state.stopRequested = true
	m.mu.Unlock()

	m.logger().Info("向 Qdrant 进程发送中断信号", m.logArgs("pid", state.cmd.Process.Pid)...)
	_ = proc.Interrupt(state.cmd.Process.Pid)
	timer := time.NewTimer(m.opts.ShutdownTimeout)
	defer timer.Stop()

	select {
	case <-state.waitDone:
		return nil
	case <-ctx.Done():
		m.logger().Warn("停止 Qdrant 超时，准备强制结束进程", m.logArgs("pid", state.cmd.Process.Pid, "reason", "context_done")...)
		if killErr := state.cmd.Process.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
			return fmt.Errorf("上下文取消后强制结束 qdrant 失败: %w", killErr)
		}
	case <-timer.C:
		m.logger().Warn("停止 Qdrant 超时，准备强制结束进程", m.logArgs("pid", state.cmd.Process.Pid, "reason", "shutdown_timeout")...)
		if killErr := state.cmd.Process.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
			return fmt.Errorf("强制结束 qdrant 失败: %w", killErr)
		}
	}

	<-state.waitDone
	return nil
}

func joinNonEmpty(parts []string) string {
	filtered := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		filtered = append(filtered, part)
	}
	return joinLines(filtered)
}

func joinLines(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	result := parts[0]
	for _, part := range parts[1:] {
		result += "\n" + part
	}
	return result
}
