package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sync"

	"muses/mygo-client/internal/contract"
	workflow "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/transfer"
)

// 每个回调服务持有一个调度器。重启引擎只恢复持久任务，不继承旧协程的调度状态。
type downloadScheduler struct {
	mu               sync.Mutex
	migrateOnOpen    bool
	inspect          transfer.Inspector
	session          string
	pending          []string
	active, starting string
	running          bool
	stopping         *downloadStop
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

// 调度锁始终先于队列文件锁。只有文件提交成功，才把本次接受的任务交给执行器。
// 暂停、切换引擎和取下一条任务都不能插入这两个操作之间。
func (s *downloadScheduler) dispatch(ctx context.Context, r downloadFileRequest) (contract.QueueResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result contract.QueueResult
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if r.Session == "" || r.Session != s.session {
		return result, staleDownloadQueue
	}
	switch r.Request.Cmd {
	case "pause", "remove":
		return s.stop(ctx, r)
	case "start":
	case "configure":
		// 以当前会话为准，避免旧快照允许更改正在排队的歌曲。
		r.Request.Ids = s.scheduled()
	default:
		return result, invalidDownloadQueue
	}
	r.Cmd = "transition"
	v, err := editDownloadQueue(ctx, r)
	if err != nil {
		return result, err
	}
	result, ok := v.(contract.QueueResult)
	if !ok {
		return result, invalidDownloadQueue
	}
	if !result.Legacy && r.Request.Cmd == "start" && len(result.Accepted) > 0 {
		result.Launch = s.add(result.Accepted)
		// 编号留在进程内，宿主只需知道是否创建执行协程。
		result.Accepted = []string{}
	}
	return result, nil
}

type downloadStop struct {
	cmd, id, token string
}

// 调用方持有调度锁。等待中的任务直接提交；活动任务要先让宿主取消并等待协程退出。
// 确认绑定操作、任务和会话，在等待期间允许执行器取走其他任务。
func (s *downloadScheduler) stop(ctx context.Context, r downloadFileRequest) (contract.QueueResult, error) {
	result := contract.QueueResult{Accepted: []string{}}
	cmd, id := r.Request.Cmd, ""
	if r.Request.Id != nil {
		id = *r.Request.Id
		if id == "" {
			return result, invalidDownloadQueue
		}
	} else if cmd == "remove" {
		return result, invalidDownloadQueue
	}

	pending, cancel := workflow.PauseDownloads(s.pending, s.active, id)
	if token := r.Request.StopToken; token != nil {
		stop := s.stopping
		if stop == nil || stop.cmd != cmd || stop.id != id || stop.token != *token {
			return result, staleDownloadQueue
		}
	} else if cancel && s.active != "" {
		// 尚未迁移的偏好队列沿用宿主事务。
		if _, err := os.Stat(downloadQueuePath()); errors.Is(err, os.ErrNotExist) {
			result.Legacy = true
			return result, nil
		} else if err != nil {
			return result, err
		}
		stop := &downloadStop{cmd: cmd, id: id, token: rand.Text()}
		s.stopping = stop
		s.pending = pending
		result.StopToken = &stop.token
		return result, nil
	}

	if cmd == "remove" {
		r.Cmd, r.ID = "remove", id
	} else {
		r.Cmd = "transition"
	}
	value, err := editDownloadQueue(ctx, r)
	if err != nil {
		return result, err
	}
	switch v := value.(type) {
	case nil:
		result.Legacy = true
	case bool:
		result.Changed = v
	case contract.QueueResult:
		result.Legacy, result.Changed = v.Legacy, v.Changed
	default:
		return result, invalidDownloadQueue
	}
	if result.Legacy {
		return result, nil
	}
	s.pending = pending
	if r.Request.StopToken != nil {
		s.stopping = nil
		if cancel {
			s.active, s.starting = "", ""
		}
	}
	return result, nil
}

func (s *downloadScheduler) add(ids []string) bool {
	s.pending = workflow.MergeDownloadStarts(s.pending, ids, s.starting)
	if stop := s.stopping; stop != nil && (stop.id == "" && len(s.pending) > 0 || slices.Contains(s.pending, stop.id)) {
		s.stopping = nil
	}
	if s.running || len(s.pending) == 0 {
		return false
	}
	s.running = true
	return true
}

func (s *downloadScheduler) scheduled() []string {
	ids := append([]string{}, s.pending...)
	if s.active != "" && !slices.Contains(ids, s.active) {
		ids = append(ids, s.active)
	}
	return ids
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
			if s.migrateOnOpen {
				if err := initializeDownloadQueue(ctx); err != nil {
					return step, err
				}
			}
			s.reset()
			s.session = r.Session
			s.stopping = nil
		}
		return step, nil
	}
	if s.session != r.Session {
		return step, staleDownloadQueue
	}
	switch r.Event {
	case "add":
		step.Launch = s.add(r.Requested)
	case "begun":
		if r.ID != s.active {
			return step, staleDownloadQueue
		}
		s.starting = ""
	case "pause":
		s.pending, step.Cancel = workflow.PauseDownloads(s.pending, s.active, r.ID)
	case "snapshot":
		step.Scheduled = s.scheduled()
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
	raw, err := readDownloadQueueFile(ctx, path)
	if errors.Is(err, os.ErrNotExist) {
		prefs, err := downloadPreferencesSnapshot(ctx, legacyDownloadSettings())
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
