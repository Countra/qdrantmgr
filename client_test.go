package qdrantmgr

import (
	"context"
	"errors"
	"testing"
)

func TestClientReturnsErrNotStartedWhenRawUnavailable(t *testing.T) {
	t.Run("nil client", func(t *testing.T) {
		var client *Client
		if _, err := client.Health(context.Background()); !errors.Is(err, ErrNotStarted) {
			t.Fatalf("nil Client 应返回 ErrNotStarted，实际为: %v", err)
		}
	})

	t.Run("empty client", func(t *testing.T) {
		client := &Client{}
		if _, err := client.ListCollections(context.Background()); !errors.Is(err, ErrNotStarted) {
			t.Fatalf("未初始化 Client 应返回 ErrNotStarted，实际为: %v", err)
		}
	})
}
