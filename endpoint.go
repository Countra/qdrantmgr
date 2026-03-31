package qdrantmgr

import "fmt"

// Endpoint 描述当前 Qdrant 服务的访问地址。
type Endpoint struct {
	Host     string
	HTTPPort int
	GRPCPort int
}

// HTTPAddr 返回带协议的 HTTP 地址。
func (e Endpoint) HTTPAddr() string {
	return fmt.Sprintf("http://%s:%d", e.Host, e.HTTPPort)
}

// GRPCAddr 返回 gRPC 访问地址。
func (e Endpoint) GRPCAddr() string {
	return fmt.Sprintf("%s:%d", e.Host, e.GRPCPort)
}
