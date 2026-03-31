package qdrantmgr

import "errors"

var (
	// ErrAlreadyStarted 表示当前管理器已经持有一个正在运行的 Qdrant 进程。
	ErrAlreadyStarted = errors.New("qdrant 服务已启动")
	// ErrNotStarted 表示当前管理器还没有启动任何 Qdrant 进程。
	ErrNotStarted = errors.New("qdrant 服务尚未启动")
)
