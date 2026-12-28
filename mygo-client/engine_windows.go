package main

import (
	"context"
	"errors"
	"sync"
	"time"
)

var engineMu sync.Mutex

// 仅兼容外部已运行的旧宿主。桌面程序没有启动 JVM 的路径。
var ensureEngineFn = func(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.New("当前操作没有独立桌面实现")
}

func engineReady(ctx context.Context) bool {
	e, err := readEndpoint()
	if err != nil {
		return false
	}
	probe, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	var health struct {
		OK  bool
		App string
	}
	return e.request(probe, local, "/health", nil, &health) == nil && health.OK && health.App == "muses-engine"
}
