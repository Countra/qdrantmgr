package qdrantmgr_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/qdrant/go-client/qdrant"

	"github.com/CountRa/qdrantmgr"
)

func TestLocalLifecycleAndRecovery(t *testing.T) {
	binaryPath := repoBinaryPath(t)
	dataDir := filepath.Join(t.TempDir(), "recover-db")

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	runtime, err := qdrantmgr.New(qdrantmgr.Options{
		BinaryPath:       binaryPath,
		DataDir:          dataDir,
		DisableTelemetry: true,
	})
	if err != nil {
		t.Fatalf("创建 Runtime 失败: %v", err)
	}
	if err := runtime.Start(ctx); err != nil {
		t.Fatalf("首次启动失败: %v", err)
	}

	if runtime.StorageMode() != qdrantmgr.StorageModeNew {
		t.Fatalf("首次启动应为新库，实际为 %s", runtime.StorageMode())
	}
	client := runtime.Client()
	if client == nil {
		t.Fatal("启动后 Client 不应为空")
	}

	spec := qdrantmgr.CollectionSpec{
		Name:       "test_docs",
		VectorSize: 4,
		Distance:   qdrant.Distance_Cosine,
	}
	if err := client.EnsureCollection(ctx, spec); err != nil {
		t.Fatalf("确保集合存在失败: %v", err)
	}

	_, err = client.UpsertPoints(ctx, &qdrant.UpsertPoints{
		CollectionName: spec.Name,
		Wait:           qdrant.PtrOf(true),
		Points: []*qdrant.PointStruct{
			{
				Id:      qdrant.NewIDNum(1),
				Vectors: qdrant.NewVectors(0.9, 0.1, 0.1, 0.3),
				Payload: qdrant.NewValueMap(map[string]any{"city": "Shanghai", "tag": "alpha"}),
			},
			{
				Id:      qdrant.NewIDNum(2),
				Vectors: qdrant.NewVectors(0.2, 0.8, 0.2, 0.4),
				Payload: qdrant.NewValueMap(map[string]any{"city": "Beijing", "tag": "beta"}),
			},
			{
				Id:      qdrant.NewIDNum(3),
				Vectors: qdrant.NewVectors(0.88, 0.12, 0.09, 0.31),
				Payload: qdrant.NewValueMap(map[string]any{"city": "Shanghai", "tag": "gamma"}),
			},
		},
	})
	if err != nil {
		t.Fatalf("写入点失败: %v", err)
	}

	count, err := client.CountPoints(ctx, &qdrant.CountPoints{
		CollectionName: spec.Name,
		Exact:          qdrant.PtrOf(true),
	})
	if err != nil {
		t.Fatalf("统计点数量失败: %v", err)
	}
	if count != 3 {
		t.Fatalf("首次写入后点数错误: got=%d want=3", count)
	}

	results, err := client.Query(ctx, &qdrant.QueryPoints{
		CollectionName: spec.Name,
		Query:          qdrant.NewQuery(0.91, 0.11, 0.10, 0.32),
		Limit:          qdrant.PtrOf(uint64(2)),
		WithPayload:    qdrant.NewWithPayload(true),
	})
	if err != nil {
		t.Fatalf("首次查询失败: %v", err)
	}
	if len(results) == 0 {
		t.Fatalf("首次查询没有返回结果")
	}

	if err := runtime.Shutdown(ctx); err != nil {
		t.Fatalf("关闭首次服务失败: %v", err)
	}

	recovered, err := qdrantmgr.New(qdrantmgr.Options{
		BinaryPath:       binaryPath,
		DataDir:          dataDir,
		DisableTelemetry: true,
	})
	if err != nil {
		t.Fatalf("创建恢复 Runtime 失败: %v", err)
	}
	if err := recovered.Start(ctx); err != nil {
		t.Fatalf("二次启动失败: %v", err)
	}
	defer func() {
		if closeErr := recovered.Close(); closeErr != nil {
			t.Fatalf("关闭恢复后的服务失败: %v", closeErr)
		}
	}()

	if recovered.StorageMode() != qdrantmgr.StorageModeExisting {
		t.Fatalf("二次启动应为旧库恢复，实际为 %s", recovered.StorageMode())
	}
	recoveredClient := recovered.Client()
	if recoveredClient == nil {
		t.Fatal("恢复后 Client 不应为空")
	}

	count, err = recoveredClient.CountPoints(ctx, &qdrant.CountPoints{
		CollectionName: spec.Name,
		Exact:          qdrant.PtrOf(true),
	})
	if err != nil {
		t.Fatalf("恢复后统计点数量失败: %v", err)
	}
	if count != 3 {
		t.Fatalf("恢复后点数错误: got=%d want=3", count)
	}

	points, err := recoveredClient.GetPoints(ctx, &qdrant.GetPoints{
		CollectionName: spec.Name,
		Ids:            []*qdrant.PointId{qdrant.NewIDNum(1)},
		WithPayload:    qdrant.NewWithPayload(true),
	})
	if err != nil {
		t.Fatalf("恢复后读取点失败: %v", err)
	}
	if len(points) != 1 {
		t.Fatalf("恢复后读取点数量错误: got=%d want=1", len(points))
	}

	scrollPoints, nextOffset, err := recoveredClient.ScrollPoints(ctx, &qdrant.ScrollPoints{
		CollectionName: spec.Name,
		Limit:          qdrant.PtrOf(uint32(10)),
		WithPayload:    qdrant.NewWithPayload(true),
	})
	if err != nil {
		t.Fatalf("恢复后扫描失败: %v", err)
	}
	if len(scrollPoints) != 3 {
		t.Fatalf("恢复后扫描数量错误: got=%d want=3", len(scrollPoints))
	}
	if nextOffset != nil {
		t.Fatalf("当前测试数据不应出现下一页 offset: got=%v", nextOffset)
	}
}

func TestRuntimeRunReturnsNilOnContextCancel(t *testing.T) {
	binaryPath := repoBinaryPath(t)
	dataDir := filepath.Join(t.TempDir(), "run-db")

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()

	runtime, err := qdrantmgr.New(qdrantmgr.Options{
		BinaryPath:       binaryPath,
		DataDir:          dataDir,
		DisableTelemetry: true,
	})
	if err != nil {
		t.Fatalf("创建 Runtime 失败: %v", err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- runtime.Run(runCtx)
	}()

	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if runtime.Client() != nil && runtime.PID() != 0 {
			cancel()
			err = <-errCh
			if err != nil {
				t.Fatalf("上下文取消后 Run 应返回 nil，实际为: %v", err)
			}
			return
		}
		time.Sleep(200 * time.Millisecond)
	}

	cancel()
	_ = <-errCh
	t.Fatal("Run 在超时内未完成启动")
}

func repoBinaryPath(t *testing.T) string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("无法定位当前测试文件")
	}

	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	binaryPath := filepath.Join(root, "bin", "qdrant.exe")
	if _, err := os.Stat(binaryPath); err != nil {
		t.Skipf("未找到 qdrant 可执行文件: %v", err)
	}
	return binaryPath
}
