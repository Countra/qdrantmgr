package qdrantmgr

import (
	"errors"
	"strings"
	"testing"
)

func TestStartupErrorIncludesUsefulContext(t *testing.T) {
	err := &StartupError{
		Err:      errors.New("ready check timeout"),
		LogTail:  "boot line",
		ExitErr:  errors.New("exit status 1"),
		HTTPAddr: "http://127.0.0.1:6333",
	}
	message := err.Error()
	checks := []string{
		"启动 qdrant 失败",
		"exit status 1",
		"http://127.0.0.1:6333/readyz",
		"boot line",
	}
	for _, item := range checks {
		if !strings.Contains(message, item) {
			t.Fatalf("StartupError 输出缺少关键内容 %q: %s", item, message)
		}
	}
}
