package main

import (
	"context"

	"muses/mygo-client/internal/transfer"
)

// 保留旧版桌面队列的命令入口，两端使用相同的文件操作。
func downloadCache(ctx context.Context, req downloadFileRequest) (any, error) {
	return (transfer.CacheCommand{Cmd: req.Cmd, ID: req.ID, Event: req.Event, Name: req.Name, Stage: req.Stage, Written: req.Written}).Apply(ctx, transferDirectory())
}

// 只操作当前任务的两个固定文件。候选保存失败时保留原备用文件和下载分片。
func manageDownloadBackup(ctx context.Context, id, event string) bool {
	return transfer.ManageBackup(ctx, transferDirectory(), id, event)
}
