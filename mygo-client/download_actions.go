package main

import (
	"context"
	"encoding/json"
)

type liveDownloads struct {
	downloadQueue
	ScheduledTaskIDs, ScheduledScrapeIDs []string
	FavoriteCandidates                   []song
	LegacyMissing                        *int `json:"missingFavorites"`
}

func readLiveDownloads(ctx context.Context) (liveDownloads, error) {
	var response liveDownloads
	if err := call(ctx, downloadsPath, nil, &response); err != nil {
		return liveDownloads{}, err
	}
	return resolveDownloads(ctx, response, false)
}

func resolveDownloads(ctx context.Context, response liveDownloads, offline bool) (liveDownloads, error) {
	if err := ctx.Err(); err != nil {
		return liveDownloads{}, err
	}
	queue := &response.downloadQueue
	if offline || response.ScheduledTaskIDs != nil {
		state, err := readDownloadState(ctx, true)
		if err != nil {
			return liveDownloads{}, err
		}
		if response.ScheduledScrapeIDs != nil {
			queue.markScrapeUploads(response.ScheduledScrapeIDs)
		}
		for i := range queue.ScrapeUploads {
			item := &queue.ScrapeUploads[i]
			item.Source = state.scrapeSource(item.SourceID)
		}
		queue.Tasks, err = state.tasks(response.ScheduledTaskIDs, offline)
		if err != nil {
			return liveDownloads{}, err
		}
	}

	return response, nil
}

func (q *downloadQueue) markScrapeUploads(ids []string) {
	scheduled := make(map[string]bool, len(ids))
	for _, id := range ids {
		scheduled[id] = true
	}
	q.ScrapeScheduled = len(ids) > 0
	for i := range q.ScrapeUploads {
		task := &q.ScrapeUploads[i]
		task.Queued = scheduled[task.ID]
		task.Uploading = task.ID == q.ScrapeUploading
	}
}

// 点击时重新读取队列。宿主在同一次存储更新中核对预期状态，防止旧操作覆盖新进度。
func (q downloadQueue) batch(id string, retry bool) (map[string]string, []string) {
	tasks := map[string]string{}
	for _, task := range q.Tasks {
		if task.ID == "" || task.Active || task.Status == "COMPLETED" || id != "" && id != task.ID || retry && task.Status != "PENDING_UPLOAD" {
			continue
		}
		tasks[task.ID] = task.Status
	}
	var uploads []string
	if retry {
		for _, task := range q.ScrapeUploads {
			if !task.Queued && !task.Uploading && task.ID != "" {
				uploads = append(uploads, task.ID)
			}
		}
	}
	return tasks, uploads
}

func changeDownload(ctx context.Context, action, id, value string) (downloadQueue, error) {
	var result downloadQueue
	if action == "favorites" {
		return startFavoriteDownloads(ctx)
	}
	if action == "start" || action == "retryUploads" {
		live, err := readLiveDownloads(ctx)
		if err != nil {
			return result, err
		}
		if live.ScheduledScrapeIDs != nil {
			tasks, uploads := live.batch(id, action == "retryUploads")
			send := func(op string, v any) error {
				data, err := json.Marshal(v)
				if err != nil {
					return err
				}
				return call(ctx, downloadsPath, map[string]string{"action": op, "value": string(data)}, &struct{}{})
			}
			if len(tasks) > 0 {
				if err := send("startBatch", tasks); err != nil {
					return result, err
				}
			}
			if len(uploads) > 0 {
				return result, send("retryScrapeBatch", uploads)
			}
			return result, nil
		}
	}
	body := map[string]string{"action": action}
	if id != "" {
		body["id"] = id
	}
	if value != "" {
		body["value"] = value
	}
	if err := call(ctx, downloadsPath, body, &result); err != nil {
		return result, err
	}
	switch action {
	case "export":
		result.Message = "已导出到设备下载目录，待上传任务仍保留"
	case "exportScrapeUpload":
		result.Message = "已导出到设备下载目录，待补传任务仍保留"
	}
	return result, nil
}
