package runtimecfg

import (
	"fmt"
	"path/filepath"
	"strings"
)

// RenderQdrantYAML 生成当前库管理本地 Qdrant 所需的最小运行时配置。
func RenderQdrantYAML(dataDir, snapshotsDir, host string, httpPort, grpcPort int, disableTelemetry bool) string {
	return fmt.Sprintf(`storage:
  storage_path: '%s'
  snapshots_path: '%s'
service:
  host: %s
  http_port: %d
  grpc_port: %d
cluster:
  enabled: false
telemetry_disabled: %t
`,
		escapeYAMLPath(dataDir),
		escapeYAMLPath(snapshotsDir),
		host,
		httpPort,
		grpcPort,
		disableTelemetry,
	)
}

func escapeYAMLPath(path string) string {
	return strings.ReplaceAll(filepath.ToSlash(path), "'", "''")
}
