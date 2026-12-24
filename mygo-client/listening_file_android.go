package main

import (
	"context"
	"errors"
	"sync/atomic"
)

var androidFiles atomic.Pointer[string]

func appDataDirectory() string {
	if path := androidFiles.Load(); path != nil {
		return *path
	}
	return ""
}

// 播放服务、同步和界面位于同一应用进程。后台写入不依赖界面是否已启动。
var listeningGate = make(chan struct{}, 1)

func lockListening(ctx context.Context) (func(), error) {
	if appDataDirectory() == "" {
		return nil, errors.New("播放记录目录尚未初始化")
	}
	select {
	case listeningGate <- struct{}{}:
		return func() { <-listeningGate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
