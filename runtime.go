package qdrantmgr

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/qdrant/go-client/qdrant"
)

// Runtime 是库对外推荐的高层入口。
//
// 它统一管理：
//
// - 本地 Qdrant 进程生命周期
// - 启动完成后的 gRPC client 建连
// - 退出时的 client 与子进程回收
//
// Runtime 本身不直接暴露点写入、查询、删除等 CRUD 便捷方法。
// 这类操作应通过 Client() 或 RawClient() 显式访问，避免把生命周期管理与数据访问混在一起。
type Runtime struct {
	manager *Manager
	client  *Client
}

// New 创建一个尚未启动的 Runtime。
//
// 调用方应继续显式调用 Start(ctx) 或 Run(ctx)。
func New(opts Options) (*Runtime, error) {
	manager, err := NewManager(opts)
	if err != nil {
		return nil, err
	}
	return &Runtime{manager: manager}, nil
}

// Start 启动本地 Qdrant，并在启动完成后建立 gRPC client 连接。
func (r *Runtime) Start(ctx context.Context) error {
	if r == nil || r.manager == nil {
		return ErrNotStarted
	}
	if r.client != nil {
		return ErrAlreadyStarted
	}

	if err := r.manager.Start(ctx); err != nil {
		return err
	}

	client, err := newClient(r.manager.Endpoint())
	if err != nil {
		_ = r.manager.Stop(context.Background())
		return err
	}

	if _, err := client.Health(ctx); err != nil {
		_ = client.Close()
		_ = r.manager.Stop(context.Background())
		return err
	}

	r.client = client
	return nil
}

// Run 启动 Runtime，并在 ctx 结束时自动执行关闭。
//
// 这个方法适合“由外部上下文整体托管生命周期”的场景。
func (r *Runtime) Run(ctx context.Context) error {
	if err := r.Start(ctx); err != nil {
		return err
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- r.Wait()
	}()

	select {
	case err := <-waitCh:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), r.shutdownTimeout())
	defer cancel()

	shutdownErr := r.Shutdown(shutdownCtx)
	waitErr := <-waitCh
	return errors.Join(shutdownErr, waitErr)
}

// Endpoint 返回当前服务地址。
func (r *Runtime) Endpoint() Endpoint {
	if r == nil || r.manager == nil {
		return Endpoint{}
	}
	return r.manager.Endpoint()
}

// PID 返回当前受管进程 ID。
func (r *Runtime) PID() int {
	if r == nil || r.manager == nil {
		return 0
	}
	return r.manager.PID()
}

// StorageMode 返回本次以新库还是旧库方式打开。
func (r *Runtime) StorageMode() StorageMode {
	if r == nil || r.manager == nil {
		return ""
	}
	return r.manager.StorageMode()
}

// Logs 返回最近日志尾部。
func (r *Runtime) Logs() string {
	if r == nil || r.manager == nil {
		return ""
	}
	return r.manager.Logs()
}

// Wait 阻塞等待受管进程退出。
func (r *Runtime) Wait() error {
	if r == nil || r.manager == nil {
		return ErrNotStarted
	}
	return r.manager.Wait()
}

// Client 返回库内的轻量 client 包装。
//
// 若 Runtime 尚未启动，则返回 nil。
func (r *Runtime) Client() *Client {
	if r == nil {
		return nil
	}
	return r.client
}

// RawClient 返回底层官方客户端。
func (r *Runtime) RawClient() *qdrant.Client {
	if r == nil || r.client == nil {
		return nil
	}
	return r.client.Raw()
}

// Health 检查 gRPC 服务是否可用。
func (r *Runtime) Health(ctx context.Context) (*qdrant.HealthCheckReply, error) {
	if r == nil || r.client == nil {
		return nil, ErrNotStarted
	}
	return r.client.Health(ctx)
}

// Shutdown 先关闭 client，再关闭本地进程。
func (r *Runtime) Shutdown(ctx context.Context) error {
	if r == nil {
		return nil
	}

	var errs []error
	if r.client != nil {
		if err := r.client.Close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭 qdrant client 失败: %w", err))
		}
		r.client = nil
	}
	if r.manager != nil {
		if err := r.manager.Stop(ctx); err != nil {
			errs = append(errs, fmt.Errorf("关闭 qdrant 进程失败: %w", err))
		}
	}
	return errors.Join(errs...)
}

// Close 使用默认超时执行 Shutdown，便于配合 defer 使用。
func (r *Runtime) Close() error {
	if r == nil || r.manager == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), r.shutdownTimeout())
	defer cancel()
	return r.Shutdown(ctx)
}

func (r *Runtime) shutdownTimeout() time.Duration {
	if r == nil || r.manager == nil {
		return defaultShutdownTimeout
	}
	return r.manager.opts.ShutdownTimeout
}
