package qdrantmgr

import (
	"net"
	"path/filepath"
	"testing"
)

func TestNormalizeOptionsFillsDefaults(t *testing.T) {
	tempDir := t.TempDir()
	opts, err := normalizeOptions(Options{
		BinaryPath: filepath.Join(tempDir, "qdrant.exe"),
		DataDir:    filepath.Join(tempDir, "data"),
	})
	if err != nil {
		t.Fatalf("归一化参数失败: %v", err)
	}
	if opts.Host != defaultHost {
		t.Fatalf("默认 Host 错误: got=%s want=%s", opts.Host, defaultHost)
	}
	if opts.ConnectHost != defaultHost {
		t.Fatalf("默认 ConnectHost 错误: got=%s want=%s", opts.ConnectHost, defaultHost)
	}
	if opts.ConfigPath == "" {
		t.Fatal("ConfigPath 不应为空")
	}
	if opts.StartupTimeout != defaultStartupTimeout {
		t.Fatalf("默认 StartupTimeout 错误: got=%s want=%s", opts.StartupTimeout, defaultStartupTimeout)
	}
	if opts.ShutdownTimeout != defaultShutdownTimeout {
		t.Fatalf("默认 ShutdownTimeout 错误: got=%s want=%s", opts.ShutdownTimeout, defaultShutdownTimeout)
	}
}

func TestNormalizeConnectHostUsesLoopbackForWildcard(t *testing.T) {
	cases := []string{"", "0.0.0.0", "::", "[::]"}
	for _, input := range cases {
		if got := normalizeConnectHost(input); got != defaultHost {
			t.Fatalf("ConnectHost 归一化错误: input=%q got=%q want=%q", input, got, defaultHost)
		}
	}
}

func TestDetectStorageModeIgnoresRuntimeFiles(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	snapshotsDir := filepath.Join(dataDir, "snapshots")
	configDir := filepath.Join(dataDir, ".qdrant-runtime")
	if err := ensureDir(snapshotsDir); err != nil {
		t.Fatalf("创建 snapshots 目录失败: %v", err)
	}
	if err := ensureDir(configDir); err != nil {
		t.Fatalf("创建 config 目录失败: %v", err)
	}

	mode, err := detectStorageMode(dataDir, snapshotsDir, configDir)
	if err != nil {
		t.Fatalf("检测存储模式失败: %v", err)
	}
	if mode != StorageModeNew {
		t.Fatalf("仅有运行时目录时应视为新库: got=%s want=%s", mode, StorageModeNew)
	}
}

func TestNextAttemptPortsIncrementsExplicitPorts(t *testing.T) {
	tempDir := t.TempDir()
	opts, err := normalizeOptions(Options{
		BinaryPath: filepath.Join(tempDir, "qdrant.exe"),
		DataDir:    filepath.Join(tempDir, "data"),
		HTTPPort:   17080,
		GRPCPort:   17081,
	})
	if err != nil {
		t.Fatalf("归一化参数失败: %v", err)
	}

	httpPort, grpcPort, err := nextAttemptPorts(opts, 2)
	if err != nil {
		t.Fatalf("计算重试端口失败: %v", err)
	}
	if httpPort != 17082 || grpcPort != 17083 {
		t.Fatalf("显式端口重试策略错误: got=(%d,%d) want=(17082,17083)", httpPort, grpcPort)
	}
}

func TestNormalizeOptionsRejectsInvalidExplicitPort(t *testing.T) {
	tempDir := t.TempDir()
	cases := []Options{
		{
			BinaryPath: filepath.Join(tempDir, "qdrant.exe"),
			DataDir:    filepath.Join(tempDir, "data-a"),
			HTTPPort:   -1,
		},
		{
			BinaryPath: filepath.Join(tempDir, "qdrant.exe"),
			DataDir:    filepath.Join(tempDir, "data-b"),
			GRPCPort:   65536,
		},
	}

	for _, input := range cases {
		if _, err := normalizeOptions(input); err == nil {
			t.Fatalf("非法端口应返回错误: %+v", input)
		}
	}
}

func TestNextAttemptPortsRejectsExplicitPortOverflow(t *testing.T) {
	tempDir := t.TempDir()
	opts, err := normalizeOptions(Options{
		BinaryPath: filepath.Join(tempDir, "qdrant.exe"),
		DataDir:    filepath.Join(tempDir, "data"),
		HTTPPort:   65535,
		GRPCPort:   65000,
	})
	if err != nil {
		t.Fatalf("归一化参数失败: %v", err)
	}

	if _, _, err := nextAttemptPorts(opts, 1); err == nil {
		t.Fatal("端口溢出时应返回错误")
	}
}

func TestEnsurePortAvailableDetectsOccupiedPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("创建测试监听失败: %v", err)
	}
	defer ln.Close()

	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("监听地址类型错误: %T", ln.Addr())
	}

	if err := ensurePortAvailable("127.0.0.1", addr.Port); err == nil {
		t.Fatal("已占用端口应返回错误")
	}
}
