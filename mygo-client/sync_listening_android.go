package main

import (
	"context"
	"time"
)

// 安卓仍由持有 DataStore 的服务在提交同步基线时合并播放记录。
func applySyncListening(context.Context, map[string]any) error { return nil }

func onlineHistory(ctx context.Context, ids []string) ([]syncHistory, error) {
	data, _, err := listenSnapshot(ctx, "", "recent_plays")
	if err != nil {
		return nil, err
	}
	var capture syncCapture
	if err := capture.captureListening(data, webdavSyncSelection{History: true}, time.Now()); err != nil {
		return nil, err
	}
	return capture.History, nil
}
