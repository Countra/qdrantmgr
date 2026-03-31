package logtail

import "sync"

// Buffer 保存启动失败时最有价值的一小段日志，便于错误定位。
type Buffer struct {
	mu       sync.Mutex
	maxBytes int
	data     []byte
}

// New 创建一个固定容量的日志尾缓冲。
func New(maxBytes int) *Buffer {
	return &Buffer{maxBytes: maxBytes}
}

// Write 实现 io.Writer，并只保留尾部内容。
func (b *Buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.data = append(b.data, p...)
	if len(b.data) > b.maxBytes {
		b.data = append([]byte(nil), b.data[len(b.data)-b.maxBytes:]...)
	}
	return len(p), nil
}

// String 返回当前缓冲内容。
func (b *Buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data)
}

// Reset 清空当前缓冲，便于在重试启动前丢弃旧日志。
func (b *Buffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = nil
}
