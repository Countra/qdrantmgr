package qdrantmgr

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"
)

const (
	defaultHost            = "127.0.0.1"
	defaultHTTPPort        = 6333
	defaultGRPCPort        = 6334
	defaultStartupTimeout  = 30 * time.Second
	defaultShutdownTimeout = 10 * time.Second
	maxPortConflictRetries = 3
)

// StorageMode 表示本次打开的数据目录状态。
type StorageMode string

const (
	// StorageModeNew 表示目录不存在或为空，将作为新库启动。
	StorageModeNew StorageMode = "new"
	// StorageModeExisting 表示目录中已存在有效内容，将复用已有数据启动。
	StorageModeExisting StorageMode = "existing"
)

// Options 定义本地 Qdrant 进程的启动选项。
type Options struct {
	BinaryPath       string
	WorkDir          string
	DataDir          string
	SnapshotsDir     string
	ConfigDir        string
	Host             string
	HTTPPort         int
	GRPCPort         int
	StartupTimeout   time.Duration
	ShutdownTimeout  time.Duration
	DisableTelemetry bool
	LogWriter        io.Writer
	Logger           Logger
}

type normalizedOptions struct {
	BinaryPath       string
	WorkDir          string
	DataDir          string
	SnapshotsDir     string
	ConfigDir        string
	ConfigPath       string
	Host             string
	ConnectHost      string
	HTTPPort         int
	GRPCPort         int
	StartupTimeout   time.Duration
	ShutdownTimeout  time.Duration
	DisableTelemetry bool
	LogWriter        io.Writer
	Logger           Logger
	AutoHTTPPort     bool
	AutoGRPCPort     bool
}

func normalizeOptions(opts Options) (normalizedOptions, error) {
	if opts.BinaryPath == "" {
		return normalizedOptions{}, errors.New("BinaryPath 不能为空")
	}
	if opts.DataDir == "" {
		return normalizedOptions{}, errors.New("DataDir 不能为空")
	}

	binaryPath, err := filepath.Abs(opts.BinaryPath)
	if err != nil {
		return normalizedOptions{}, fmt.Errorf("解析 BinaryPath 失败: %w", err)
	}
	dataDir, err := filepath.Abs(opts.DataDir)
	if err != nil {
		return normalizedOptions{}, fmt.Errorf("解析 DataDir 失败: %w", err)
	}

	workDir := opts.WorkDir
	if workDir == "" {
		workDir = filepath.Dir(binaryPath)
	}
	workDir, err = filepath.Abs(workDir)
	if err != nil {
		return normalizedOptions{}, fmt.Errorf("解析 WorkDir 失败: %w", err)
	}

	snapshotsDir := opts.SnapshotsDir
	if snapshotsDir == "" {
		snapshotsDir = filepath.Join(dataDir, "snapshots")
	}
	snapshotsDir, err = filepath.Abs(snapshotsDir)
	if err != nil {
		return normalizedOptions{}, fmt.Errorf("解析 SnapshotsDir 失败: %w", err)
	}

	configDir := opts.ConfigDir
	if configDir == "" {
		configDir = filepath.Join(dataDir, ".qdrant-runtime")
	}
	configDir, err = filepath.Abs(configDir)
	if err != nil {
		return normalizedOptions{}, fmt.Errorf("解析 ConfigDir 失败: %w", err)
	}

	httpPort := opts.HTTPPort
	if httpPort == 0 {
		httpPort, err = pickFreePort()
		if err != nil {
			return normalizedOptions{}, fmt.Errorf("分配 HTTP 端口失败: %w", err)
		}
	} else if err := validateExplicitPort("HTTPPort", httpPort); err != nil {
		return normalizedOptions{}, err
	}

	grpcPort := opts.GRPCPort
	if grpcPort == 0 {
		grpcPort, err = pickFreePort()
		if err != nil {
			return normalizedOptions{}, fmt.Errorf("分配 gRPC 端口失败: %w", err)
		}
	} else if err := validateExplicitPort("GRPCPort", grpcPort); err != nil {
		return normalizedOptions{}, err
	}

	if httpPort == grpcPort {
		return normalizedOptions{}, errors.New("HTTPPort 与 GRPCPort 不能相同")
	}

	host := opts.Host
	if host == "" {
		host = defaultHost
	}

	startupTimeout := opts.StartupTimeout
	if startupTimeout <= 0 {
		startupTimeout = defaultStartupTimeout
	}

	shutdownTimeout := opts.ShutdownTimeout
	if shutdownTimeout <= 0 {
		shutdownTimeout = defaultShutdownTimeout
	}

	return normalizedOptions{
		BinaryPath:       binaryPath,
		WorkDir:          workDir,
		DataDir:          dataDir,
		SnapshotsDir:     snapshotsDir,
		ConfigDir:        configDir,
		ConfigPath:       filepath.Join(configDir, "qdrant.yaml"),
		Host:             host,
		ConnectHost:      normalizeConnectHost(host),
		HTTPPort:         httpPort,
		GRPCPort:         grpcPort,
		StartupTimeout:   startupTimeout,
		ShutdownTimeout:  shutdownTimeout,
		DisableTelemetry: opts.DisableTelemetry,
		LogWriter:        opts.LogWriter,
		Logger:           opts.Logger,
		AutoHTTPPort:     opts.HTTPPort == 0,
		AutoGRPCPort:     opts.GRPCPort == 0,
	}, nil
}

func normalizeConnectHost(host string) string {
	switch host {
	case "", "0.0.0.0", "::", "[::]":
		return defaultHost
	default:
		return host
	}
}

func ensureDir(path string) error {
	if err := os.MkdirAll(path, 0o755); err != nil {
		return fmt.Errorf("创建目录 %q 失败: %w", path, err)
	}
	return nil
}

func pickFreePort() (int, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort(defaultHost, "0"))
	if err != nil {
		return 0, err
	}
	defer ln.Close()

	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("无法解析监听地址: %T", ln.Addr())
	}
	return addr.Port, nil
}

func nextAttemptPorts(base normalizedOptions, attempt int) (int, int, error) {
	if attempt == 0 {
		return base.HTTPPort, base.GRPCPort, nil
	}

	httpPort, err := nextAttemptPort(base.HTTPPort, base.AutoHTTPPort, attempt)
	if err != nil {
		return 0, 0, err
	}
	grpcPort, err := nextAttemptPort(base.GRPCPort, base.AutoGRPCPort, attempt)
	if err != nil {
		return 0, 0, err
	}

	for httpPort == grpcPort {
		grpcPort, err = nextAttemptPort(base.GRPCPort, true, attempt)
		if err != nil {
			return 0, 0, err
		}
	}

	return httpPort, grpcPort, nil
}

func nextAttemptPort(basePort int, auto bool, attempt int) (int, error) {
	if !auto {
		port := basePort + attempt
		if err := validateExplicitPort("retryPort", port); err != nil {
			return 0, err
		}
		return port, nil
	}
	return pickFreePort()
}

func validateExplicitPort(field string, port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("%s 必须在 1~65535 之间", field)
	}
	return nil
}

func detectStorageMode(dataDir, snapshotsDir, configDir string) (StorageMode, error) {
	info, err := os.Stat(dataDir)
	if errors.Is(err, os.ErrNotExist) {
		return StorageModeNew, nil
	}
	if err != nil {
		return "", fmt.Errorf("检查数据目录失败: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("DataDir 不是目录: %s", dataDir)
	}

	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return "", fmt.Errorf("读取数据目录失败: %w", err)
	}

	ignored := map[string]struct{}{
		filepath.Base(snapshotsDir): {},
		filepath.Base(configDir):    {},
	}
	for _, entry := range entries {
		if _, skip := ignored[entry.Name()]; skip {
			continue
		}
		return StorageModeExisting, nil
	}

	return StorageModeNew, nil
}
