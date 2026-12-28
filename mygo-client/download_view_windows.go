package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// 仅浏览时不启动或重启引擎。操作任务仍先通过 readLiveDownloads 核对调度状态。
func downloadView(ctx context.Context) (liveDownloads, error) {
	if err := ctx.Err(); err != nil {
		return liveDownloads{}, err
	}
	e, err := readEndpoint()
	if err != nil && !errors.Is(err, errEngineNotStarted) {
		return liveDownloads{}, err
	}
	if err == nil {
		var response liveDownloads
		err = e.request(ctx, local, downloadsPath, nil, &response)
		if err == nil {
			return resolveDownloads(ctx, response, false)
		}
		// 认证失败、超时或响应异常不代表调度器已经停止。
		if !errors.Is(err, windows.WSAECONNREFUSED) {
			return liveDownloads{}, err
		}
	}
	uploads, err := readPendingUploads()
	if err != nil {
		return liveDownloads{}, err
	}
	var offline liveDownloads
	offline.ScrapeUploads = uploads
	return resolveDownloads(ctx, offline, true)
}

func readPendingUploads() ([]pendingScrapeUpload, error) {
	raw, err := os.ReadFile(filepath.Join(appDataDirectory(), "pending-scrape-uploads", "tasks.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 只读取摘要，不把本地路径、远端地址或持久化的旧调度标记交给界面。
	var rows []struct{ ID, Title, SourceID, Error string }
	invalid := errors.New("无法读取待补传任务，已保留原文件")
	if json.Unmarshal(raw, &rows) != nil || rows == nil {
		return nil, invalid
	}
	uploads := make([]pendingScrapeUpload, 0, len(rows))
	for _, row := range rows {
		if row.ID == "" {
			return nil, invalid
		}
		uploads = append(uploads, pendingScrapeUpload{ID: row.ID, Title: row.Title, SourceID: row.SourceID, Error: row.Error})
	}
	return uploads, nil
}
