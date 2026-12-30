package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"golang.org/x/sys/windows"
	"muses/mygo-client/internal/contract"
	workflow "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/preferences"
)

func downloadQueuePath() string { return filepath.Join(appDataDirectory(), "downloads-v1.json") }

var invalidDownloadQueue = errors.New("下载队列格式异常，已保留原文件")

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

// 独立队列一旦存在，即使为空也不能重新导入旧任务。
func downloadPreferencesSnapshot(ctx context.Context, path string, keys ...string) (preferences.Snapshot, error) {
	raw, err := readDownloadQueueFile(ctx, downloadQueuePath())
	if errors.Is(err, os.ErrNotExist) {
		return preferences.Load(path, append(keys, "download_queue_v1")...)
	}
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, invalidDownloadQueue
	}
	prefs := preferences.Snapshot{}
	if len(keys) > 0 {
		prefs, err = preferences.Load(path, keys...)
		if err != nil {
			return nil, err
		}
	}
	prefs["download_queue_v1"] = string(raw)
	return prefs, nil
}

type downloadFileRequest struct {
	Cmd, Stage, ID, Name string
	Written              bool
	Session, Event       string
	Requested            []string
	Uploading            bool
	Revision             *string
	Patch                contract.TransferPatch
	Request              contract.QueueTransition
	Binding              string
	Arguments            json.RawMessage
	Embedded             *string
	Plan                 contract.FavoriteBatch
	Favorites            []contract.FavoriteSelection
	Quality              *string
	Task                 json.RawMessage
	Previous             *string
}

func (scheduler *downloadScheduler) reply(ctx context.Context, data []byte) []byte {
	var req downloadFileRequest
	if json.Unmarshal(data, &req) != nil {
		return []byte(`{"error":"下载队列请求无效"}`)
	}
	var value any
	var err error
	switch req.Cmd {
	case "cacheStage", "cacheFinish", "cacheClean":
		value, err = downloadCache(ctx, req)
	case "inspect":
		value, err = inspectDownloadFile(ctx, req.ID, req.Name)
	case "backup":
		value = manageDownloadBackup(ctx, req.ID, req.Event)
	case "dispatch":
		value, err = scheduler.dispatch(ctx, req)
	case "schedule":
		value, err = scheduler.step(ctx, req)
	case "transition", "insert", "remove", "favorites", "execute":
		value, err = editDownloadQueue(ctx, req)
	default:
		value, err = updateDownloadFile(ctx, req)
	}
	if err != nil {
		msg := "无法保存下载队列，请刷新后重试"
		if req.Cmd == "cacheStage" || req.Cmd == "cacheFinish" {
			msg = "本地音频缓存写入失败，请检查磁盘空间后重试"
		}
		if req.Cmd == "inspect" {
			msg = "无法读取下载音频，请重试"
		}
		if errors.Is(err, invalidDownloadQueue) || errors.Is(err, staleDownloadQueue) {
			msg = err.Error()
		}
		reply, _ := json.Marshal(map[string]string{"error": msg})
		return reply
	}
	reply, _ := json.Marshal(map[string]any{"value": value})
	return reply
}

var staleDownloadQueue = errors.New("下载队列已变化，请刷新后重试")
var queueStageName = regexp.MustCompile(`^\.muses-queue-[0-9]+\.tmp$`)

// 宿主将完整候选写到同目录，回调只传临时文件名和原版本，避免歌词等大字段超过消息限制。
func updateDownloadFile(ctx context.Context, req downloadFileRequest) (bool, error) {
	path := downloadQueuePath()
	unlock, err := lockPlayerFile(ctx, path)
	if err != nil {
		return false, err
	}
	defer unlock()
	raw, err := readDownloadQueueFile(ctx, path)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return false, err
	}
	switch req.Cmd {
	case "commit":
		if !queueStageName.MatchString(req.Stage) {
			return false, invalidDownloadQueue
		}
		if missing != (req.Revision == nil) || !missing && fmt.Sprintf("%x", sha256.Sum256(raw)) != *req.Revision {
			return false, staleDownloadQueue
		}
		if !missing {
			if _, _, err = downloadRows(raw, "", ""); err != nil {
				return false, err
			}
		}
		stage := filepath.Join(filepath.Dir(path), req.Stage)
		info, err := os.Lstat(stage)
		if err != nil || !info.Mode().IsRegular() {
			return false, invalidDownloadQueue
		}
		// 核对并刷盘同一个临时文件，避免把整份队列再写一次。
		f, err := os.OpenFile(stage, os.O_RDWR, 0)
		if err != nil {
			return false, err
		}
		actual, err := f.Stat()
		if err == nil && !os.SameFile(info, actual) {
			err = invalidDownloadQueue
		}
		if err == nil {
			var next []byte
			next, err = io.ReadAll(f)
			if err == nil {
				_, _, err = downloadRows(next, "", "")
			}
		}
		if err == nil {
			err = f.Sync()
		}
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return false, err
		}
		if err = ctx.Err(); err != nil {
			return false, err
		}
		err = renameDownloadQueue(ctx, stage, path)
		return err == nil, err
	case "progress":
		if missing {
			return false, staleDownloadQueue
		}
		return saveQueueProgress(ctx, path, raw, req.ID, req.Patch)
	}
	return false, invalidDownloadQueue
}

func downloadRows(raw []byte, id string, phase contract.DownloadStatus) ([]json.RawMessage, int, error) {
	return parseDownloadRows(raw, id, phase, nil)
}

func parseDownloadRows(raw []byte, id string, phase contract.DownloadStatus, summary *[]contract.QueueRow) ([]json.RawMessage, int, error) {
	var rows []json.RawMessage
	if json.Unmarshal(raw, &rows) != nil || rows == nil {
		return nil, -1, invalidDownloadQueue
	}
	seen := make(map[string]bool, len(rows))
	index := -1
	for i, row := range rows {
		var key struct {
			Status         contract.DownloadStatus
			ID             string
			Track          *contract.TrackKey
			LocalAudioPath *string
			Target         *struct{ Kind string }
		}
		if json.Unmarshal(row, &key) != nil || key.ID == "" || seen[key.ID] || key.Track == nil || key.Track.Id == "" {
			return nil, -1, invalidDownloadQueue
		}
		seen[key.ID] = true
		if summary != nil {
			item := contract.QueueRow{Track: *key.Track, Id: key.ID, Status: key.Status, Local: key.LocalAudioPath != nil}
			if item.Status == "" {
				item.Status = "WAITING"
			}
			if key.Target != nil {
				if key.Target.Kind == "" {
					key.Target.Kind = "DEVICE"
				}
				item.Kind = &key.Target.Kind
			}
			*summary = append(*summary, item)
		}
		if key.ID == id && key.Status == phase {
			index = i
		}
	}
	return rows, index, nil
}

type downloadEdit struct {
	fields  map[string]json.RawMessage
	changed bool
}

func (e *downloadEdit) set(key string, value any, clear bool) {
	if clear {
		if _, exists := e.fields[key]; exists {
			delete(e.fields, key)
			e.changed = true
		}
		return
	}
	data, _ := json.Marshal(value)
	if string(data) != "null" && string(data) != string(e.fields[key]) {
		e.fields[key] = data
		e.changed = true
	}
}

// 进度只覆盖对应阶段的计数和提示，保留歌曲引用、歌词与未知字段。
func saveQueueProgress(ctx context.Context, path string, raw []byte, id string, p contract.TransferPatch) (bool, error) {
	rows, i, err := downloadRows(raw, id, p.Phase)
	if err != nil || i < 0 {
		return false, err
	}
	var edit downloadEdit
	if err = json.Unmarshal(rows[i], &edit.fields); err != nil {
		return false, err
	}
	set := edit.set
	switch p.Phase {
	case "DOWNLOADING":
		set("downloadedBytes", p.DownloadedBytes, false)
		set("totalBytes", p.TotalBytes, p.ClearTotalBytes)
		set("resumeValidator", p.ResumeValidator, p.ClearResumeValidator)
	case "UPLOADING":
		set("transferredBytes", p.TransferredBytes, false)
		set("transferMessage", p.TransferMessage, p.ClearTransferMessage)
	default:
		return false, invalidDownloadQueue
	}
	if !edit.changed {
		return false, nil
	}
	if rows[i], err = json.Marshal(edit.fields); err != nil {
		return false, err
	}
	if err = ctx.Err(); err != nil {
		return false, err
	}
	err = writeDownloadRows(ctx, path, rows)
	return err == nil, err
}

func writeDownloadRows(ctx context.Context, path string, rows []json.RawMessage) error {
	return writePlayerFileWithRename(path, rows, func(from, to string) error { return renameDownloadQueue(ctx, from, to) })
}

// 检查旧任务和写入必须在同一把锁内完成，防止过期的替换或删除影响新任务。
func editDownloadQueue(ctx context.Context, req downloadFileRequest) (any, error) {
	path := downloadQueuePath()
	unlock, err := lockPlayerFile(ctx, path)
	if err != nil {
		return nil, err
	}
	defer unlock()
	raw, err := readDownloadQueueFile(ctx, path)
	if errors.Is(err, os.ErrNotExist) {
		if req.Cmd == "transition" {
			return contract.QueueResult{Legacy: true, Accepted: []string{}}, nil
		}
		// 尚未迁移，由宿主从旧设置读取后首次提交完整队列。
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var summary []contract.QueueRow
	rows, _, err := parseDownloadRows(raw, "", "", &summary)
	if err != nil {
		return nil, err
	}
	switch req.Cmd {
	case "execute":
		for i, item := range summary {
			if item.Id != req.ID {
				continue
			}
			next, ok := workflow.ApplyDownloadExecution(req.Binding, req.Arguments, rows[i], req.Embedded)
			if !ok {
				return nil, invalidDownloadQueue
			}
			if next == nil || bytes.Equal(rows[i], next) {
				return false, nil
			}
			rows[i] = next
			return true, writeDownloadRows(ctx, path, rows)
		}
		return false, nil
	case "favorites":
		return saveFavoriteBatch(ctx, path, rows, summary, req)
	case "insert":
		var task contract.DownloadTask
		if json.Unmarshal(req.Task, &task) != nil || task.Id == "" || task.Track.Id == "" {
			return nil, invalidDownloadQueue
		}
		edit := workflow.PlanDownloadCommit(summary, task.Track.Id, req.Previous)
		if edit.Index == nil {
			return edit, nil
		}
		for _, row := range summary {
			if row.Id == task.Id {
				return nil, staleDownloadQueue
			}
		}
		if *edit.Index < 0 {
			rows = append(rows, req.Task)
		} else {
			rows[*edit.Index] = req.Task
		}
		return edit, writeDownloadRows(ctx, path, rows)
	case "remove":
		for i, row := range summary {
			if row.Id != req.ID {
				continue
			}
			// 暂停完成后若任务又被启动，不能在传输过程中删除记录。
			if row.Status.Active() {
				return nil, staleDownloadQueue
			}
			return true, writeDownloadRows(ctx, path, slices.Delete(rows, i, i+1))
		}
		return false, nil
	case "transition":
		result, err := applyQueueTransition(req.Request, rows, summary)
		if err == nil && result.Changed {
			err = writeDownloadRows(ctx, path, rows)
		}
		return result, err
	}
	return nil, invalidDownloadQueue
}

func applyQueueTransition(req contract.QueueTransition, rows []json.RawMessage, summary []contract.QueueRow) (contract.QueueResult, error) {
	result := contract.QueueResult{Accepted: []string{}}
	switch req.Cmd {
	case "start", "pause", "configure", "recover":
	default:
		return result, invalidDownloadQueue
	}
	edit := workflow.PlanQueueTransition(req, summary)
	if edit.Accepted == nil {
		return result, invalidDownloadQueue
	}
	result.Accepted = edit.Accepted
	for i, item := range summary {
		patch, ok := edit.Patches[item.Id]
		if !ok {
			continue
		}
		var row downloadEdit
		if err := json.Unmarshal(rows[i], &row.fields); err != nil {
			return result, err
		}
		row.set("status", patch.Status, false)
		row.set("quality", patch.Quality, false)
		row.set("target", patch.Target, false)
		row.set("error", patch.Error, patch.ClearError)
		if row.changed {
			var err error
			if rows[i], err = json.Marshal(row.fields); err != nil {
				return result, err
			}
			result.Changed = true
		}
	}
	return result, nil
}

// 收藏快照由宿主在偏好事务内提供，队列版本和待恢复任务在文件锁内再次核对。
func saveFavoriteBatch(ctx context.Context, path string, rows []json.RawMessage, summary []contract.QueueRow, req downloadFileRequest) (contract.FavoriteQueueResult, error) {
	var result contract.FavoriteQueueResult
	edit := workflow.PlanQueueFavorites(req.Plan, summary, req.Favorites, req.Quality)
	if edit == nil {
		return result, nil
	}
	result.Accepted = &edit.Accepted
	if len(edit.Keep) == len(rows) && len(edit.Add) == 0 {
		return result, nil
	}
	next := make([]json.RawMessage, 0, len(edit.Keep)+len(edit.Add))
	for _, i := range edit.Keep {
		next = append(next, rows[i])
	}
	for _, add := range edit.Add {
		track := req.Favorites[add.Source].Track
		if track.Id == "" {
			return result, invalidDownloadQueue
		}
		row, err := json.Marshal(map[string]any{"id": add.Id, "track": track, "quality": add.Quality, "status": "WAITING"})
		if err != nil {
			return result, err
		}
		next = append(next, row)
	}
	if err := writeDownloadRows(ctx, path, next); err != nil {
		return result, err
	}
	result.Changed = true
	return result, nil
}
