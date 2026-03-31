# qdrantmgr API 说明

这份文档面向直接集成 `github.com/CountRa/qdrantmgr` 的调用方，重点说明：

- 哪个对象负责什么
- 推荐调用顺序
- 常见接口应该走哪一层
- 什么时候退回官方 `go-client`

## 1. 先看结论

优先按下面的规则使用：

1. 需要统一托管本地 Qdrant 生命周期时，用 `Runtime`
2. 只想管理进程、不想要库内 client 时，用 `Manager`
3. 常见集合和点操作，用 `Client`
4. 碰到未封装能力时，用 `RawClient`

一句话概括：

- 生命周期走 `Runtime` / `Manager`
- 数据访问走 `Client` / `RawClient`

不要再把这两类职责混在一个对象上使用。

## 2. 推荐调用顺序

### 2.1 推荐路径：`Runtime`

```go
runtime, err := qdrantmgr.New(opts)
if err != nil {
	return err
}

if err := runtime.Start(ctx); err != nil {
	return err
}
defer runtime.Close()

client := runtime.Client()
if client == nil {
	return qdrantmgr.ErrNotStarted
}

endpoint := runtime.Endpoint()
fmt.Println(endpoint.HTTPAddr())
fmt.Println(endpoint.GRPCAddr())
```

这个顺序适合绝大多数服务端程序。

### 2.2 托管式路径：`Run(ctx)`

```go
runtime, err := qdrantmgr.New(opts)
if err != nil {
	return err
}

return runtime.Run(ctx)
```

适用场景：

- 后台守护进程
- 需要由 `context.Context` 统一驱动整个生命周期
- 不希望在调用方手写启动和关闭流程

### 2.3 端口冲突处理

`Runtime.Start` 和 `Runtime.Run` 内部会先检查本地端口占用，只在确认端口已被占用时才切换端口重试：

- 首次尝试之外，额外重试最多 3 次
- 显式端口按原值递增重试
- 自动端口每次重新选取空闲端口
- 若端口预检查持续失败，则在耗尽重试后返回端口错误
- 若端口可用但 Qdrant 启动后仍未通过就绪检查，则直接返回该次启动错误

因此，成功启动后的实际地址应以 `Endpoint()` 返回值为准，而不是以调用前传入的端口值为准。

### 2.4 低层路径：`Manager`

```go
manager, err := qdrantmgr.NewManager(opts)
if err != nil {
	return err
}

if err := manager.Start(ctx); err != nil {
	return err
}
defer manager.Stop(context.Background())

endpoint := manager.Endpoint()
```

适用场景：

- 你已经有自己的 Qdrant SDK 包装
- 你只想借用本地进程管理能力

## 3. 公开类型说明

### 3.1 `Options`

`Options` 是本地进程启动参数。

关键字段：

- `BinaryPath`
  - 本地 Qdrant 可执行文件路径，必填。
- `DataDir`
  - 数据目录，必填。
- `WorkDir`
  - 子进程工作目录。未提供时默认使用 `BinaryPath` 所在目录。
- `SnapshotsDir`
  - 快照目录。未提供时默认使用 `DataDir/snapshots`。
- `ConfigDir`
  - 运行时配置目录。未提供时默认使用 `DataDir/.qdrant-runtime`。
- `Host`
  - 监听地址。默认 `127.0.0.1`。
- `HTTPPort` / `GRPCPort`
  - 传 `0` 时自动分配空闲端口。
- `StartupTimeout`
  - 启动阶段等待 `/readyz` 的超时控制。
- `ShutdownTimeout`
  - 停止阶段等待优雅退出的超时控制。
- `DisableTelemetry`
  - 是否关闭 telemetry。
- `LogWriter`
  - 接收原始子进程输出。
- `Logger`
  - 接收库内结构化日志。

### 3.2 `Runtime`

`Runtime` 是对外推荐的主入口。

职责：

- 管理本地 Qdrant 进程生命周期
- 在启动完成后建立 gRPC client
- 在关闭时统一回收 client 和子进程

主要方法：

- `New(opts)`
- `Start(ctx)`
- `Run(ctx)`
- `Shutdown(ctx)`
- `Close()`
- `Wait()`
- `Endpoint()`
- `PID()`
- `Logs()`
- `StorageMode()`
- `Client()`
- `RawClient()`
- `Health(ctx)`

不建议期待它提供：

- `UpsertPoints`
- `Query`
- `DeletePoints`
- `CountPoints`

这类方法应从 `Client` 访问。

### 3.3 `Manager`

`Manager` 是更低层的本地进程管理器。

职责只有进程生命周期：

- `Start(ctx)`
- `Stop(ctx)`
- `Wait()`
- `Endpoint()`
- `PID()`
- `Logs()`
- `StorageMode()`

推荐使用它的情况：

- 你自己要管理官方 client 的创建与关闭
- 你不需要库内 `Client`
- 你只想拿地址和进程状态

### 3.4 `Client`

`Client` 是对官方 `qdrant.Client` 的轻量包装。

设计原则：

- 覆盖高频常用操作
- 对空指针和空请求做更明确的错误返回
- 错误信息尽量带动作语义和集合名
- 保留 `Raw()` 逃生口

当前提供的方法：

- `Health`
- `CreateCollection`
- `EnsureCollection`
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
- `Raw`
- `Close`

### 3.5 `RawClient`

`RawClient` 指官方 `*qdrant.Client`。

推荐在这些情况下使用：

- 需要当前库未封装的新接口
- 需要完整控制底层请求结构
- 要接入官方新特性，而库内暂时还没补 helper

可以从两处拿到：

- `runtime.RawClient()`
- `runtime.Client().Raw()`

### 3.6 `CollectionSpec`

`CollectionSpec` 只服务最常见的“单向量集合确保存在”场景。

适合：

- 首次初始化集合
- 启动后做幂等校验

不适合：

- 多向量集合
- 高级索引调优
- 完整 collection schema 管理

## 4. 哪些接口该走哪一层

### 4.1 生命周期接口

这些接口应该走 `Runtime` 或 `Manager`：

- 启动本地服务
- 关闭本地服务
- 等待进程退出
- 获取 HTTP / gRPC 地址
- 读取 PID
- 读取日志尾部
- 判断是新库还是旧库恢复

对应接口：

- `Runtime.Start`
- `Runtime.Run`
- `Runtime.Shutdown`
- `Runtime.Close`
- `Runtime.Wait`
- `Manager.Start`
- `Manager.Stop`
- `Manager.Wait`

### 4.2 常见数据访问接口

这些接口应该走 `Client`：

- 创建或校验集合
- 写入点
- 删除点
- 扫描点
- 相似度查询
- 统计点数

对应接口：

- `Client.EnsureCollection`
- `Client.UpsertPoints`
- `Client.DeletePoints`
- `Client.GetPoints`
- `Client.ScrollPoints`
- `Client.CountPoints`
- `Client.Query`

### 4.3 高级或未封装接口

这些场景直接走 `RawClient`：

- 需要官方新增能力
- 需要当前库没有 helper 的接口
- 需要完全控制底层 protobuf 请求

## 5. 常见集成模式

### 5.1 嵌入到现有 Go 服务

推荐做法：

1. 服务启动时创建 `Runtime`
2. 调 `Start(ctx)` 拉起本地 Qdrant
3. 业务层通过 `runtime.Client()` 做常见读写
4. 退出时调 `Shutdown(ctx)` 或 `Close()`

示例：

```go
runtime, err := qdrantmgr.New(opts)
if err != nil {
	return err
}
if err := runtime.Start(ctx); err != nil {
	return err
}
defer runtime.Close()

client := runtime.Client()
if client == nil {
	return qdrantmgr.ErrNotStarted
}

if err := client.EnsureCollection(ctx, qdrantmgr.CollectionSpec{
	Name:       "demo_articles",
	VectorSize: 4,
	Distance:   qdrant.Distance_Cosine,
}); err != nil {
	return err
}
```

### 5.2 仅作为本地依赖管理器

如果你的项目已经有自己的仓储层：

1. `NewManager(opts)`
2. `Start(ctx)`
3. `Endpoint()`
4. 自己创建官方 `qdrant.Client`

这样 `qdrantmgr` 只负责本地进程，不介入你的访问层设计。

## 6. 日志集成

### 6.1 `Logger` 接口

库内只要求调用方提供：

```go
type Logger interface {
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
	Error(msg string, args ...any)
}
```

### 6.2 为什么只保留最小日志接口

这样设计的目的是：

- 避免公共库强耦合某个具体日志框架
- 让调用方自由决定日志格式和输出位置
- 降低库的外部依赖面

### 6.3 `LogWriter` 与 `Logger` 的区别

- `Logger`
  - 用于库内结构化日志，例如启动、停止、超时、失败摘要。
- `LogWriter`
  - 用于接收 Qdrant 子进程原始 stdout/stderr。

两者可以同时使用。

## 7. 错误模型

### 7.1 哨兵错误

- `ErrAlreadyStarted`
- `ErrNotStarted`

### 7.2 `StartupError`

启动阶段失败时，优先判断 `*StartupError`：

```go
var startupErr *qdrantmgr.StartupError
if errors.As(err, &startupErr) {
	fmt.Println(startupErr.HTTPAddr)
	fmt.Println(startupErr.LogTail)
}
```

它通常包含：

- 原始错误
- 子进程退出错误
- 就绪探针地址
- 最近日志尾部

## 8. 边界与限制

- 当前只考虑本地 Qdrant 生命周期
- 不处理远程托管
- 不处理容器编排
- `Client` 不是完整 SDK 替代品
- 自动端口分配使用“先探测再绑定”，存在少量竞争窗口

## 9. 迁移提示

如果你之前把高层生命周期对象同时当成 CRUD client 使用，现在建议拆成两步：

1. 生命周期走 `Runtime`
2. 数据访问走 `runtime.Client()`

也就是从：

```go
// 旧思路
service.XXX()
```

改成：

```go
// 新思路
client := runtime.Client()
client.XXX()
```

这样接口边界更清楚，后续也更容易扩展和维护。
