package main

import (
	"encoding/json"
	"testing"
)

func TestDownloadProgress(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		done, total  int64
		detail       string
	}{
		{"下载", `"status":"DOWNLOADING"`, 50, 100, ""},
		{"保存", `"status":"SAVING","transferTotalBytes":80`, 20, 80, ""},
		{"上传", `"status":"UPLOADING","transferMessage":"上传歌词","transferTotalBytes":40`, 20, 40, "上传歌词"},
		{"等待上传", `"status":"PENDING_UPLOAD"`, 20, 0, ""},
		{"上传失败", `"status":"FAILED","targetKind":"WEBDAV","failureStage":"UPLOADING"`, 20, 0, "上传失败"},
		{"旧任务保存失败", `"status":"FAILED","transferTotalBytes":0`, 20, 0, "保存失败"},
		{"下载失败", `"status":"FAILED","failureStage":"DOWNLOADING","transferTotalBytes":80`, 50, 100, ""},
		{"跳过", `"status":"COMPLETED","skippedExisting":true`, 50, 100, "同名歌曲，已跳过"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := `{"tasks":[{"id":"1","downloadedBytes":50,"totalBytes":100,"transferredBytes":20,` +
				`"qualityWarning":"音质","warningItems":["歌词","音质","歌词","封面"],` + tc.fields + `}]}`
			var queue downloadQueue
			if err := json.Unmarshal([]byte(data), &queue); err != nil || len(queue.Tasks) != 1 {
				t.Fatal(queue, err)
			}
			task := queue.Tasks[0]
			if task.ID != "1" || task.Bytes != tc.done || task.TotalBytes != tc.total || task.StatusDetail != tc.detail || task.Warnings != "歌词\n封面" {
				t.Fatalf("下载任务展示错误 %+v", task)
			}
		})
	}
}

func TestLegacyDownloadProgress(t *testing.T) {
	var task downloadTask
	if err := json.Unmarshal([]byte(`{"bytes":8,"totalBytes":16,"statusDetail":"上传失败","warnings":"歌词"}`), &task); err != nil {
		t.Fatal(err)
	}
	if task.Bytes != 8 || task.TotalBytes != 16 || task.StatusDetail != "上传失败" || task.Warnings != "歌词" {
		t.Fatal(task)
	}
}
