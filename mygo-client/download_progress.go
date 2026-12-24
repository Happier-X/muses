package main

import (
	"encoding/json"
	"strings"
)

type downloadProgress struct {
	RequestedQualityKey                       string
	DownloadedBytes                           *int64
	TransferredBytes                          int64
	TransferTotalBytes                        *int64
	FailureStage, TargetKind, TransferMessage string
	SkippedExisting                           bool
	WarningItems                              []string
}

// 下载与写入目标可能有不同的总大小。按当前阶段选择一对进度值。
func (task *downloadTask) UnmarshalJSON(data []byte) error {
	type fields downloadTask
	var raw struct {
		fields
		downloadProgress
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*task = downloadTask(raw.fields)
	if raw.DownloadedBytes == nil {
		// 旧宿主已计算好进度和状态文案。
		return nil
	}
	task.applyProgress(raw.downloadProgress)
	return nil
}

func (task *downloadTask) applyProgress(raw downloadProgress) {
	if task.Quality == "" {
		task.Quality = downloadQualityLabel(task.QualityKey)
	}
	if raw.RequestedQualityKey != "" {
		task.RequestedQuality = downloadQualityLabel(raw.RequestedQualityKey)
	}
	task.Bytes = *raw.DownloadedBytes
	saving := task.Status == "SAVING" || task.Status == "UPLOADING" || task.Status == "PENDING_UPLOAD" ||
		task.Status == "FAILED" && (raw.FailureStage == "SAVING" || raw.FailureStage == "UPLOADING" ||
			raw.FailureStage == "" && raw.TransferTotalBytes != nil)
	if saving {
		task.Bytes, task.TotalBytes = raw.TransferredBytes, 0
		if raw.TransferTotalBytes != nil {
			task.TotalBytes = *raw.TransferTotalBytes
		}
	}
	switch {
	case raw.SkippedExisting:
		task.StatusDetail = "同名歌曲，已跳过"
	case task.Status == "UPLOADING":
		task.StatusDetail = raw.TransferMessage
	case task.Status == "FAILED" && saving:
		task.StatusDetail = "保存失败"
		if raw.TargetKind == "WEBDAV" {
			task.StatusDetail = "上传失败"
		}
	}
	seen := map[string]bool{task.QualityWarning: true}
	var warnings []string
	for _, warning := range raw.WarningItems {
		if !seen[warning] {
			seen[warning] = true
			warnings = append(warnings, warning)
		}
	}
	task.Warnings = strings.Join(warnings, "\n")
}
