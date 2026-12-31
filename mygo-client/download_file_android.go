package main

import (
	"context"
	"errors"
	"os"
)

// 下载服务与界面共用进程。独立的队列锁避免下载进度写入阻塞播放历史。
var downloadGate = make(chan struct{}, 1)

func lockPlayerFile(ctx context.Context, path string) (func(), error) {
	if appDataDirectory() == "" || path != downloadQueuePath() {
		return nil, errors.New("下载队列目录尚未初始化")
	}
	select {
	case downloadGate <- struct{}{}:
		return func() { <-downloadGate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func renameDownloadQueue(ctx context.Context, from, to string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(from, to)
}
func readDownloadQueueFile(ctx context.Context, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}
