package main

import (
	"context"
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// Windows 读取队列时可能短暂阻止替换。只重试重命名，保持写锁并复用已刷盘的文件。
func renameDownloadQueue(ctx context.Context, from, to string) error {
	return retryDownloadQueueIO(ctx, func() error { return os.Rename(from, to) }, true)
}

func retryDownloadQueueIO(ctx context.Context, operation func() error, rename bool) error {
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := operation()
		// 读取时只重试共享冲突，真实的权限错误直接交给调用方。
		retry := errors.Is(err, windows.ERROR_SHARING_VIOLATION) || (rename && errors.Is(err, windows.ERROR_ACCESS_DENIED))
		if attempt >= 10 || !retry {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// 只重试读取，队列锁、状态转换和写入仍由调用方管理。
func readDownloadQueueFile(ctx context.Context, path string) ([]byte, error) {
	var raw []byte
	err := retryDownloadQueueIO(ctx, func() error {
		var err error
		raw, err = os.ReadFile(path)
		return err
	}, false)
	return raw, err
}
