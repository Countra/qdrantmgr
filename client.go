package qdrantmgr

import (
	"context"
	"fmt"

	"github.com/qdrant/go-client/qdrant"
)

// Client 是官方 qdrant.Client 的轻量封装。
//
// 这个类型主要用于：
//
// - 在本库启动完成后，为调用方暴露一个稳定、较小的访问面
// - 为常见操作补充空值检查和更清晰的错误信息
// - 保留 Raw 逃生口，便于调用方访问官方 client 的全部能力
//
// 它不是一个完整替代官方 SDK 的二次封装。
type Client struct {
	raw *qdrant.Client
}

func (c *Client) requireRaw() (*qdrant.Client, error) {
	if c == nil || c.raw == nil {
		return nil, ErrNotStarted
	}
	return c.raw, nil
}

func newClient(endpoint Endpoint) (*Client, error) {
	raw, err := qdrant.NewClient(&qdrant.Config{
		Host:                   endpoint.Host,
		Port:                   endpoint.GRPCPort,
		PoolSize:               1,
		SkipCompatibilityCheck: true,
	})
	if err != nil {
		return nil, fmt.Errorf("创建 qdrant 客户端失败: %w", err)
	}
	return &Client{raw: raw}, nil
}

// Raw 返回底层官方客户端，方便扩展未封装的方法。
func (c *Client) Raw() *qdrant.Client {
	if c == nil {
		return nil
	}
	return c.raw
}

// Close 关闭底层 gRPC 连接。
func (c *Client) Close() error {
	if c == nil || c.raw == nil {
		return nil
	}
	return c.raw.Close()
}

// Health 检查 gRPC 服务是否可用。
func (c *Client) Health(ctx context.Context) (*qdrant.HealthCheckReply, error) {
	raw, err := c.requireRaw()
	if err != nil {
		return nil, err
	}
	reply, err := raw.HealthCheck(ctx)
	if err != nil {
		return nil, fmt.Errorf("执行 gRPC health check 失败: %w", err)
	}
	return reply, nil
}

// CreateCollection 直接透传官方建集合能力。
func (c *Client) CreateCollection(ctx context.Context, req *qdrant.CreateCollection) error {
	if req == nil {
		return fmt.Errorf("CreateCollection 请求不能为空")
	}
	raw, err := c.requireRaw()
	if err != nil {
		return err
	}
	if err := raw.CreateCollection(ctx, req); err != nil {
		return fmt.Errorf("创建集合 %q 失败: %w", req.GetCollectionName(), err)
	}
	return nil
}

// EnsureCollection 确保集合存在；若已存在则校验单向量配置是否匹配。
func (c *Client) EnsureCollection(ctx context.Context, spec CollectionSpec) error {
	if err := spec.validate(); err != nil {
		return err
	}

	exists, err := c.CollectionExists(ctx, spec.Name)
	if err != nil {
		return err
	}
	if !exists {
		return c.CreateCollection(ctx, &qdrant.CreateCollection{
			CollectionName: spec.Name,
			VectorsConfig: qdrant.NewVectorsConfig(&qdrant.VectorParams{
				Size:     spec.VectorSize,
				Distance: spec.Distance,
			}),
		})
	}

	info, err := c.GetCollection(ctx, spec.Name)
	if err != nil {
		return err
	}

	params := info.GetConfig().GetParams().GetVectorsConfig().GetParams()
	if params == nil {
		return fmt.Errorf("集合 %q 已存在，但不是默认单向量配置", spec.Name)
	}
	if params.GetSize() != spec.VectorSize {
		return fmt.Errorf("集合 %q 维度不匹配: 期望 %d, 实际 %d", spec.Name, spec.VectorSize, params.GetSize())
	}
	if params.GetDistance() != spec.Distance {
		return fmt.Errorf("集合 %q 距离函数不匹配: 期望 %s, 实际 %s", spec.Name, spec.Distance.String(), params.GetDistance().String())
	}
	return nil
}

// CollectionExists 检查集合是否存在。
func (c *Client) CollectionExists(ctx context.Context, name string) (bool, error) {
	raw, err := c.requireRaw()
	if err != nil {
		return false, err
	}
	exists, err := raw.CollectionExists(ctx, name)
	if err != nil {
		return false, fmt.Errorf("检查集合 %q 是否存在失败: %w", name, err)
	}
	return exists, nil
}

// GetCollection 获取集合详细信息。
func (c *Client) GetCollection(ctx context.Context, name string) (*qdrant.CollectionInfo, error) {
	raw, err := c.requireRaw()
	if err != nil {
		return nil, err
	}
	info, err := raw.GetCollectionInfo(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("获取集合 %q 信息失败: %w", name, err)
	}
	return info, nil
}

// ListCollections 列出全部集合名。
func (c *Client) ListCollections(ctx context.Context) ([]string, error) {
	raw, err := c.requireRaw()
	if err != nil {
		return nil, err
	}
	names, err := raw.ListCollections(ctx)
	if err != nil {
		return nil, fmt.Errorf("列出集合失败: %w", err)
	}
	return names, nil
}

// DeleteCollection 删除整个集合。
func (c *Client) DeleteCollection(ctx context.Context, name string) error {
	raw, err := c.requireRaw()
	if err != nil {
		return err
	}
	if err := raw.DeleteCollection(ctx, name); err != nil {
		return fmt.Errorf("删除集合 %q 失败: %w", name, err)
	}
	return nil
}

// UpsertPoints 写入或覆盖点。
func (c *Client) UpsertPoints(ctx context.Context, req *qdrant.UpsertPoints) (*qdrant.UpdateResult, error) {
	if req == nil {
		return nil, fmt.Errorf("UpsertPoints 请求不能为空")
	}
	raw, err := c.requireRaw()
	if err != nil {
		return nil, err
	}
	result, err := raw.Upsert(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("写入集合 %q 失败: %w", req.GetCollectionName(), err)
	}
	return result, nil
}

// DeletePoints 删除指定点。
func (c *Client) DeletePoints(ctx context.Context, req *qdrant.DeletePoints) (*qdrant.UpdateResult, error) {
	if req == nil {
		return nil, fmt.Errorf("DeletePoints 请求不能为空")
	}
	raw, err := c.requireRaw()
	if err != nil {
		return nil, err
	}
	result, err := raw.Delete(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("删除集合 %q 的点失败: %w", req.GetCollectionName(), err)
	}
	return result, nil
}

// DeletePointsByID 是按 ID 删除点的便捷方法。
func (c *Client) DeletePointsByID(ctx context.Context, collection string, wait bool, ids ...*qdrant.PointId) (*qdrant.UpdateResult, error) {
	return c.DeletePoints(ctx, &qdrant.DeletePoints{
		CollectionName: collection,
		Wait:           qdrant.PtrOf(wait),
		Points:         qdrant.NewPointsSelector(ids...),
	})
}

// GetPoints 按 ID 读取点。
func (c *Client) GetPoints(ctx context.Context, req *qdrant.GetPoints) ([]*qdrant.RetrievedPoint, error) {
	if req == nil {
		return nil, fmt.Errorf("GetPoints 请求不能为空")
	}
	raw, err := c.requireRaw()
	if err != nil {
		return nil, err
	}
	points, err := raw.Get(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("读取集合 %q 的点失败: %w", req.GetCollectionName(), err)
	}
	return points, nil
}

// ScrollPoints 执行分页扫描，并返回下一页 offset。
func (c *Client) ScrollPoints(ctx context.Context, req *qdrant.ScrollPoints) ([]*qdrant.RetrievedPoint, *qdrant.PointId, error) {
	if req == nil {
		return nil, nil, fmt.Errorf("ScrollPoints 请求不能为空")
	}
	raw, err := c.requireRaw()
	if err != nil {
		return nil, nil, err
	}
	points, offset, err := raw.ScrollAndOffset(ctx, req)
	if err != nil {
		return nil, nil, fmt.Errorf("扫描集合 %q 失败: %w", req.GetCollectionName(), err)
	}
	return points, offset, nil
}

// CountPoints 统计符合条件的点数量。
func (c *Client) CountPoints(ctx context.Context, req *qdrant.CountPoints) (uint64, error) {
	if req == nil {
		return 0, fmt.Errorf("CountPoints 请求不能为空")
	}
	raw, err := c.requireRaw()
	if err != nil {
		return 0, err
	}
	count, err := raw.Count(ctx, req)
	if err != nil {
		return 0, fmt.Errorf("统计集合 %q 失败: %w", req.GetCollectionName(), err)
	}
	return count, nil
}

// Query 执行最新官方统一查询接口 QueryPoints。
func (c *Client) Query(ctx context.Context, req *qdrant.QueryPoints) ([]*qdrant.ScoredPoint, error) {
	if req == nil {
		return nil, fmt.Errorf("QueryPoints 请求不能为空")
	}
	raw, err := c.requireRaw()
	if err != nil {
		return nil, err
	}
	points, err := raw.Query(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("查询集合 %q 失败: %w", req.GetCollectionName(), err)
	}
	return points, nil
}
