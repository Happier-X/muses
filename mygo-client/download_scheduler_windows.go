package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sync"

	"muses/mygo-client/internal/contract"
	workflow "muses/mygo-client/internal/metadata"
)

// 每个回调服务持有一个调度器。重启引擎只恢复持久任务，不继承旧协程的调度状态。
type downloadScheduler struct {
	mu               sync.Mutex
	session          string
	pending          []string
	active, starting string
	running          bool
}

// 直接返回文件中的任务，避免重新编码时覆盖省略字段的默认值或丢失歌词。
type downloadStep struct {
	contract.QueueScheduleStep
	Raw json.RawMessage `json:"task,omitempty"`
}

func (s *downloadScheduler) reset() {
	s.pending = nil
	s.active, s.starting = "", ""
	s.running = false
}

func (s *downloadScheduler) step(ctx context.Context, r downloadFileRequest) (downloadStep, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var step downloadStep
	if err := ctx.Err(); err != nil {
		return step, err
	}
	if r.Session == "" {
		return step, staleDownloadQueue
	}
	if r.Event == "open" {
		if s.session != r.Session {
			s.reset()
			s.session = r.Session
		}
		return step, nil
	}
	if s.session != r.Session {
		return step, staleDownloadQueue
	}
	switch r.Event {
	case "add":
		s.pending = workflow.MergeDownloadStarts(s.pending, r.Requested, s.starting)
		step.Launch = !s.running && len(s.pending) > 0
		if step.Launch {
			s.running = true
		}
	case "begun":
		if r.ID != s.active {
			return step, staleDownloadQueue
		}
		s.starting = ""
	case "pause":
		s.pending, step.Cancel = workflow.PauseDownloads(s.pending, s.active, r.ID)
	case "snapshot":
		step.Scheduled = append([]string{}, s.pending...)
		if s.active != "" && !slices.Contains(step.Scheduled, s.active) {
			step.Scheduled = append(step.Scheduled, s.active)
		}
	case "next":
		// 宿主等待上一任务结束后才取下一条。队列读失败时保留调度状态供调用方清理。
		if len(s.pending) > 0 {
			rows, positions, err := scheduledDownloadRows(ctx)
			if err != nil {
				return step, err
			}
			index, id, remaining := workflow.NextDownload(s.pending, positions)
			if index >= 0 {
				s.pending = remaining
				s.active, s.starting = id, id
				if len(rows[index]) > contract.SnapshotLimit {
					step.FileId = &id
				} else {
					step.Raw = rows[index]
				}
				return step, nil
			}
		}
		s.reset()
		step.Stop = !r.Uploading
	case "reset":
		s.reset()
	default:
		return step, invalidDownloadQueue
	}
	return step, nil
}

func scheduledDownloadRows(ctx context.Context) ([]json.RawMessage, map[string]int, error) {
	path := downloadQueuePath()
	unlock, err := lockPlayerFile(ctx, path)
	if err != nil {
		return nil, nil, err
	}
	defer unlock()
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		cfg, err := platformUpdateConfig(ctx)
		if err != nil {
			return nil, nil, err
		}
		prefs, err := downloadPreferencesSnapshot(cfg.LegacySettings)
		if err != nil {
			return nil, nil, err
		}
		raw = []byte(prefs.String("download_queue_v1"))
		if len(raw) == 0 {
			return nil, nil, nil
		}
	} else if err != nil {
		return nil, nil, err
	}
	var summary []contract.QueueRow
	rows, _, err := parseDownloadRows(raw, "", "", &summary)
	if err != nil {
		return nil, nil, err
	}
	positions := make(map[string]int, len(summary))
	for i, row := range summary {
		if !row.Status.Active() && row.Status != "COMPLETED" {
			positions[row.Id] = i
		}
	}
	return rows, positions, ctx.Err()
}
