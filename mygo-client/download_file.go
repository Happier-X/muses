package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"muses/mygo-client/internal/contract"
	workflow "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/preferences"
	"muses/mygo-client/internal/transfer"
)

func downloadQueuePath() string { return filepath.Join(appDataDirectory(), "downloads-v1.json") }

var invalidDownloadQueue = errors.New("下载队列格式异常，已保留原文件")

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
	ByTrack              bool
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
		inspect := scheduler.inspect
		if inspect == nil {
			inspect = inspectMobileDownload
		}
		value, err = inspect(ctx, req.ID, req.Name)
	case "backup":
		value = manageDownloadBackup(ctx, req.ID, req.Event)
	case "lookup", "notification":
		value, err = queryDownloadQueue(ctx, req)
	case "dispatch":
		value, err = scheduler.dispatch(ctx, req)
	case "schedule":
		var step downloadStep
		step, err = scheduler.step(ctx, req)
		// 只有跨桥响应需要限制大小，桌面执行器可以直接使用已选中的原始行。
		if len(step.Raw) > contract.SnapshotLimit {
			step.FileId, step.Raw = &step.id, nil
		}
		value = step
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
		if err = transfer.FinishDownloadFile(f, err); err != nil {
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

type downloadRowHeader struct {
	Status         contract.DownloadStatus
	ID             string
	Track          *contract.TrackKey
	LocalAudioPath *string
	Target         *struct{ Kind string }
}

func downloadRows(raw []byte, id string, phase contract.DownloadStatus) ([]json.RawMessage, int, error) {
	rows, index, status, err := findDownloadRow(raw, id)
	if status != phase {
		index = -1
	}
	return rows, index, err
}

// 即使命中也要校验后续记录，避免改写包含重复编号或损坏行的队列。
func findDownloadRow(raw []byte, id string) ([]json.RawMessage, int, contract.DownloadStatus, error) {
	index := -1
	var status contract.DownloadStatus
	rows, err := parseDownloadRows(raw, func(i int, key downloadRowHeader) {
		if key.ID == id {
			index, status = i, key.Status
		}
	})
	if err != nil {
		return nil, -1, "", err
	}
	return rows, index, status, nil
}

func downloadRowsWithSummary(raw []byte) ([]json.RawMessage, []contract.QueueRow, error) {
	var summary []contract.QueueRow
	rows, err := parseDownloadRows(raw, func(_ int, key downloadRowHeader) {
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
		summary = append(summary, item)
	})
	return rows, summary, err
}

func parseDownloadRows(raw []byte, visit func(int, downloadRowHeader)) ([]json.RawMessage, error) {
	// 直接从数组读取任务头，跳过歌词等大字段。保留旧字段匹配、合并和严格 UTF-8 校验，
	// 统一返回队列损坏错误时无需为了复现旧版错误顺序而预扫整行。
	d := jsontext.NewDecoder(bytes.NewBuffer(raw), json.DefaultOptionsV1(),
		json.ReportErrorsWithLegacySemantics(false), jsontext.AllowInvalidUTF8(false))
	if tok, err := d.ReadToken(); err != nil || tok.Kind() != '[' {
		return nil, invalidDownloadQueue
	}
	rows := []json.RawMessage{}
	seen := map[string]bool{}
	var key downloadRowHeader
	for d.PeekKind() != ']' {
		start := d.InputOffset()
		key = downloadRowHeader{}
		if jsonv2.UnmarshalDecode(d, &key) != nil || key.ID == "" || seen[key.ID] || key.Track == nil || key.Track.Id == "" {
			return nil, invalidDownloadQueue
		}
		// 偏移从上一行末尾开始。去掉分隔符，原样保留行内空白、未知字段和大段歌词。
		end := d.InputOffset()
		row := bytes.TrimLeft(raw[start:end:end], ", \t\r\n")
		i := len(rows)
		rows = append(rows, row)
		seen[key.ID] = true
		visit(i, key)
	}
	if _, err := d.ReadToken(); err != nil || len(bytes.TrimSpace(raw[d.InputOffset():])) != 0 {
		return nil, invalidDownloadQueue
	}
	return rows, nil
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
	return writePlayerStream(path, func(w io.Writer) error {
		out := bufio.NewWriter(w)
		out.WriteByte('[')
		for i, row := range rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			if i > 0 {
				out.WriteByte(',')
			}
			if _, err := out.Write(row); err != nil {
				return err
			}
		}
		out.WriteByte(']')
		return out.Flush()
	}, func(from, to string) error { return renameDownloadQueue(ctx, from, to) })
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
	if req.Cmd == "execute" || req.Cmd == "remove" {
		rows, i, status, err := findDownloadRow(raw, req.ID)
		if err != nil || i < 0 {
			return false, err
		}
		if req.Cmd == "remove" {
			// 暂停完成后若任务又被启动，不能在传输过程中删除记录。
			if status.Active() {
				return nil, staleDownloadQueue
			}
			return true, writeDownloadRows(ctx, path, slices.Delete(rows, i, i+1))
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
	rows, summary, err := downloadRowsWithSummary(raw)
	if err != nil {
		return nil, err
	}
	switch req.Cmd {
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
