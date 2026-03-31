package qdrantmgr

import (
	"fmt"

	"github.com/qdrant/go-client/qdrant"
)

// CollectionSpec 用于声明一个最常见的单向量集合定义。
type CollectionSpec struct {
	Name       string
	VectorSize uint64
	Distance   qdrant.Distance
}

func (s CollectionSpec) validate() error {
	if s.Name == "" {
		return fmt.Errorf("集合名不能为空")
	}
	if s.VectorSize == 0 {
		return fmt.Errorf("向量维度必须大于 0")
	}
	return nil
}
