package qdrantmgr

import (
	"io"
	"strings"
	"testing"
)

type recordingLogger struct {
	entries []string
}

func (l *recordingLogger) Info(msg string, args ...any) {
	l.entries = append(l.entries, "info:"+msg)
}

func (l *recordingLogger) Warn(msg string, args ...any) {
	l.entries = append(l.entries, "warn:"+msg)
}

func (l *recordingLogger) Error(msg string, args ...any) {
	l.entries = append(l.entries, "error:"+msg)
}

func TestEnsureLoggerFallsBackToNop(t *testing.T) {
	logger := ensureLogger(nil)
	logger.Info("hello")
	logger.Warn("warn")
	logger.Error("error")
}

func TestManagerLogArgsInjectsComponent(t *testing.T) {
	mgr := &Manager{}
	args := mgr.logArgs("key", "value")
	if len(args) != 4 {
		t.Fatalf("日志参数数量错误: got=%d want=4", len(args))
	}
	if args[0] != "component" || args[1] != "qdrantmgr" {
		t.Fatalf("组件标识缺失: %v", args)
	}
}

func TestRecordingLoggerCanBeUsedAsLibraryLogger(t *testing.T) {
	logger := &recordingLogger{}
	opts := Options{
		BinaryPath: "./bin/qdrant.exe",
		DataDir:    "./data",
		LogWriter:  io.Discard,
		Logger:     logger,
	}
	_, _ = normalizeOptions(opts)
	logger.Info("开始")
	if len(logger.entries) != 1 || !strings.HasPrefix(logger.entries[0], "info:") {
		t.Fatalf("自定义日志器未记录信息日志: %v", logger.entries)
	}
}
