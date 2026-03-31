// Package qdrantmgr 提供本地 Qdrant 进程的启动、关闭、就绪检查与可选客户端访问能力。
//
// 这个模块的定位是“本地 Qdrant 生命周期管理库”，而不是完整的业务向量 SDK。
// 典型用法是：
//
//  1. 调用 New 创建 Runtime
//  2. 通过 Start(ctx) 或 Run(ctx) 托管本地 qdrant 可执行文件生命周期
//  3. 通过 Endpoint 获取 HTTP / gRPC 地址
//  4. 按需通过 Runtime.Client 或 Runtime.RawClient 访问底层 Qdrant 能力
//
// 如果调用方已经自行管理远程 Qdrant 实例，本库通常不应作为首选依赖。
package qdrantmgr
