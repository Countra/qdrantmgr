# qdrantmgr

`qdrantmgr` 是一个面向 **本地 Qdrant 可执行文件托管** 的 Go 公共库。

它解决的是这类场景：

- 你的 Go 服务需要在本机拉起 `qdrant` / `qdrant.exe`
- 你希望自动处理运行时配置、端口、就绪检查和退出清理
- 你希望启动完成后拿到可直接使用的 Qdrant Go client
- 你不希望库本身绑死 Zap、slog、logrus 等具体日志实现
- 你希望在端口冲突时自动做有限次数重试，而不是直接失败

它**不负责**：

- 远程 Qdrant 托管
- 容器或 Kubernetes 编排
- 业务 REST API
- 业务 payload 设计
- 完整向量 DSL 或完整 SDK 二次封装

## 1. 公开分层

这个库对外分成 4 层，建议按职责使用：

| 层 | 适用场景 | 典型接口 |
| --- | --- | --- |
| `Runtime` | 推荐默认入口，统一托管生命周期与 client | `New` `Start` `Run` `Shutdown` `Client` |
| `Manager` | 你只想管理本地进程，不想要库内 client | `NewManager` `Start` `Stop` `Endpoint` |
| `Client` | 常见集合/点操作，需要更清晰的错误包装 | `EnsureCollection` `UpsertPoints` `Query` |
| `RawClient` | 你要直接使用官方 `go-client` 全量能力 | `Runtime.RawClient()` `Client.Raw()` |

最重要的边界是：

- `Runtime` 负责生命周期
- `Client` 负责常见数据访问
- `RawClient` 负责高级或未封装能力

`Runtime` 本身**不直接提供**点写入、删除、查询等 CRUD 便捷方法，避免把进程管理和数据访问混成一个对象。

## 2. 安装方式

### 2.1 作为独立公共模块

```bash
go get github.com/CountRa/qdrantmgr
```

### 2.2 在当前仓库内开发

主项目当前通过 `replace` 使用仓库内模块：

```go
require github.com/CountRa/qdrantmgr v0.0.0

replace github.com/CountRa/qdrantmgr => ./lib/qdrantmgr
```

如果后续把库拆到独立仓库，只需要移除 `replace` 即可。

## 3. 推荐调用方式

### 3.1 默认推荐：`Runtime`

```go
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/qdrant/go-client/qdrant"

	"github.com/CountRa/qdrantmgr"
)

type slogAdapter struct {
	logger *slog.Logger
}

func (l slogAdapter) Info(msg string, args ...any) {
	l.logger.Info(msg, args...)
}

func (l slogAdapter) Warn(msg string, args ...any) {
	l.logger.Warn(msg, args...)
}

func (l slogAdapter) Error(msg string, args ...any) {
	l.logger.Error(msg, args...)
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	runtime, err := qdrantmgr.New(qdrantmgr.Options{
		BinaryPath:       `D:\app\bin\qdrant.exe`,
		DataDir:          `D:\app\data\vector-db`,
		DisableTelemetry: true,
		Logger:           slogAdapter{logger: logger},
	})
	if err != nil {
		panic(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	if err := runtime.Start(ctx); err != nil {
		panic(err)
	}
	defer runtime.Close()

	fmt.Println("HTTP:", runtime.Endpoint().HTTPAddr())
	fmt.Println("gRPC:", runtime.Endpoint().GRPCAddr())
	fmt.Println("PID:", runtime.PID())
	fmt.Println("StorageMode:", runtime.StorageMode())

	client := runtime.Client()
	if client == nil {
		panic("runtime 已启动但 client 为空")
	}

	if err := client.EnsureCollection(ctx, qdrantmgr.CollectionSpec{
		Name:       "demo_articles",
		VectorSize: 4,
		Distance:   qdrant.Distance_Cosine,
	}); err != nil {
		panic(err)
	}
}
```

### 3.2 整体托管：`Run(ctx)`

如果你希望把整个本地 Qdrant 生命周期交给上层 `context.Context`，可以直接使用：

```go
runtime, err := qdrantmgr.New(opts)
if err != nil {
	return err
}

return runtime.Run(ctx)
```

`Run(ctx)` 的语义是：

- 启动本地 Qdrant
- 建立 gRPC client
- 阻塞等待直到 `ctx.Done()` 或子进程退出
- `ctx.Done()` 后自动执行关闭

这适合守护进程、后台 worker、长生命周期服务。

## 3.3 端口冲突重试策略

库在启动前会主动检查 `HTTPPort` 和 `GRPCPort` 是否已被占用；若确认端口已被占用，则会自动换端口重试，额外重试次数最多不超过 3 次：

- 显式指定端口时，按原端口递增重试，例如首轮 `17080`，最多继续尝试 `17081`、`17082`、`17083`
- 传入 `0` 自动分配端口时，每次重试都会重新挑选空闲端口
- 如果端口预检查始终失败，则会在耗尽重试后直接返回错误
- 如果端口可用但 Qdrant 仍未通过就绪检查，则直接返回该次启动错误，不再误判为端口冲突

因此，调用方不应假设最终端口一定等于传入值，实际绑定结果应始终以 `Start` 成功后的 `Endpoint()` 为准。

## 4. 什么时候用哪一层

### 4.1 用 `Runtime`

当你需要：

- 启动本地 Qdrant
- 获取地址、PID、存储模式
- 同时拿到一个可直接使用的 client

优先使用：

- `New(opts)`
- `Start(ctx)` 或 `Run(ctx)`
- `Shutdown(ctx)` / `Close()`
- `Client()` / `RawClient()`

### 4.2 用 `Manager`

当你已经有自己的 DAL 或 SDK 包装层，只想让 `qdrantmgr` 负责本地进程时，使用：

- `NewManager(opts)`
- `Start(ctx)`
- `Endpoint()`
- `Stop(ctx)`

这种模式下，你可以自己根据 `Endpoint().GRPCAddr()` 创建官方 client。

### 4.3 用 `Client`

当你只需要常见集合/点操作，并希望拿到更明确的错误包装时，使用：

- `EnsureCollection`
- `CreateCollection`
- `CollectionExists`
- `GetCollection`
- `ListCollections`
- `DeleteCollection`
- `UpsertPoints`
- `DeletePoints`
- `DeletePointsByID`
- `GetPoints`
- `ScrollPoints`
- `CountPoints`
- `Query`

### 4.4 用 `RawClient`

当你需要：

- 官方 `go-client` 的完整能力
- 当前库未封装的方法
- 更底层的请求结构控制

直接使用：

- `runtime.RawClient()`
- `runtime.Client().Raw()`

## 5. 日志集成

库内只依赖一个最小日志接口：

```go
type Logger interface {
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
	Error(msg string, args ...any)
}
```

这意味着：

- 日志格式由调用方决定
- 彩色输出、JSON 输出、写文件、写控制台都由调用方决定
- 库不会强制绑定某个日志框架

### 5.1 适配 `slog`

```go
type slogAdapter struct {
	logger *slog.Logger
}

func (l slogAdapter) Info(msg string, args ...any) {
	l.logger.Info(msg, args...)
}

func (l slogAdapter) Warn(msg string, args ...any) {
	l.logger.Warn(msg, args...)
}

func (l slogAdapter) Error(msg string, args ...any) {
	l.logger.Error(msg, args...)
}
```

### 5.2 适配 Zap

```go
type zapAdapter struct {
	logger *zap.SugaredLogger
}

func (l zapAdapter) Info(msg string, args ...any) {
	l.logger.Infow(msg, args...)
}

func (l zapAdapter) Warn(msg string, args ...any) {
	l.logger.Warnw(msg, args...)
}

func (l zapAdapter) Error(msg string, args ...any) {
	l.logger.Errorw(msg, args...)
}
```

### 5.3 原始子进程输出

如果你还希望拿到 Qdrant 子进程原始 stdout/stderr，可以传 `Options.LogWriter`。

适合：

- 写入文件
- 转发到调用方自己的拆行器
- 做额外的诊断缓存

## 6. Options 说明

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `BinaryPath` | 是 | 本地 Qdrant 可执行文件路径 |
| `DataDir` | 是 | Qdrant 数据目录 |
| `WorkDir` | 否 | 子进程工作目录，默认取 `BinaryPath` 所在目录 |
| `SnapshotsDir` | 否 | 快照目录，默认 `DataDir/snapshots` |
| `ConfigDir` | 否 | 运行时配置目录，默认 `DataDir/.qdrant-runtime` |
| `Host` | 否 | 监听地址，默认 `127.0.0.1` |
| `HTTPPort` | 否 | HTTP 端口，传 `0` 时自动分配 |
| `GRPCPort` | 否 | gRPC 端口，传 `0` 时自动分配 |
| `StartupTimeout` | 否 | 启动等待超时，默认 30 秒 |
| `ShutdownTimeout` | 否 | 停止等待超时，默认 10 秒 |
| `DisableTelemetry` | 否 | 是否关闭 Qdrant telemetry |
| `LogWriter` | 否 | 接收 Qdrant 原始 stdout/stderr |
| `Logger` | 否 | 接收库内结构化日志 |

## 7. 错误模型

### 7.1 哨兵错误

- `ErrAlreadyStarted`
- `ErrNotStarted`

### 7.2 启动错误

启动阶段若失败，优先用 `errors.As` 判断 `*StartupError`：

```go
var startupErr *qdrantmgr.StartupError
if errors.As(err, &startupErr) {
	fmt.Println(startupErr.LogTail)
}
```

`StartupError` 尽量补充：

- 原始错误
- 子进程退出错误
- 就绪探针地址
- 最近日志尾部

## 8. 当前约束

- 当前只考虑本地 Qdrant 生命周期管理
- 当前不抽象远程托管或在线数据库引擎
- 当前自动分配端口使用“先探测后绑定”策略，存在少量端口竞争窗口
- `Client` 只覆盖常见操作，不追求完整替代官方 SDK

## 9. 升级说明

当前版本的推荐入口已经统一到 `Runtime`：

- 使用 `New + Start`
- 或使用 `New + Run`

不再推荐把“一步启动并直接返回已启动实例”的重副作用接口作为主入口，也不再推荐在生命周期对象上直接混入 CRUD 调用。

更详细的公开接口说明见 [docs/API.md](./docs/API.md)。
