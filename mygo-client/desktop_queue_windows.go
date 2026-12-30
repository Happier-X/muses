package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"muses/mygo-client/internal/contract"
	"muses/mygo-client/internal/preferences"
)

// 队列操作与取任务共用一把锁，传输期间释放。暂停要等文件句柄关闭后再删除任务。
type desktopQueue struct {
	sync.Mutex
	scheduler downloadScheduler
	path      string
	cancel    context.CancelFunc
	done      chan struct{}
	prompt    sync.Mutex
	duplicate downloadDuplicate
	answer    chan bool
}

var nativeQueue desktopQueue

func (q *desktopQueue) init(ctx context.Context) error {
	path := downloadQueuePath()
	if q.path == path {
		return nil
	}
	unlock, err := lockPlayerFile(ctx, path)
	if err != nil {
		return err
	}
	defer unlock()
	prefs, err := downloadPreferencesSnapshot(ctx, filepath.Join(appDataDirectory(), "muses_settings.preferences_pb"))
	if err != nil {
		return err
	}
	raw := prefs.String("download_queue_v1")
	if raw == "" {
		raw = "[]"
	}
	var summary []contract.QueueRow
	rows, _, err := parseDownloadRows([]byte(raw), "", "", &summary)
	if err != nil {
		return err
	}
	_, err = applyQueueTransition(contract.QueueTransition{Cmd: "recover"}, rows, summary)
	if err != nil {
		return err
	}
	if err = writeDownloadRows(ctx, path, rows); err != nil {
		return err
	}
	q.scheduler.session = "desktop"
	q.path = path
	return nil
}
func desktopSnapshot(ctx context.Context) (liveDownloads, error) {
	var live liveDownloads
	// 补传记录独立存储，等待文件解除占用时不阻塞下载调度。
	uploads, err := readPendingUploads(ctx)
	if err != nil {
		return live, err
	}
	live.ScrapeUploads = uploads
	nativeQueue.Lock()
	live.ScheduledTaskIDs = nativeQueue.scheduler.scheduled()
	nativeQueue.Unlock()
	scrapeUploads.Lock()
	live.ScheduledScrapeIDs = append([]string{}, scrapeUploads.ids...)
	if len(scrapeUploads.ids) > 0 {
		live.ScrapeUploading = scrapeUploads.ids[0]
	}
	scrapeUploads.Unlock()
	return live, ctx.Err()
}

func desktopTarget(d downloadState, key string) (*contract.DownloadTarget, error) {
	if key == "" {
		key = d.target.key()
	}
	label, ok := d.labels[key]
	p := strings.SplitN(key, ":", 3)
	if !ok || len(p) != 3 {
		return nil, errors.New("下载目录已失效，请重新选择")
	}
	t := &contract.DownloadTarget{Kind: contract.DownloadTargetKind(p[0]), Directory: p[2], Label: label}
	if p[1] != "" {
		t.SourceId = &p[1]
	}
	return t, nil
}
func desktopTasks(ctx context.Context) ([]contract.DownloadTask, error) {
	raw, err := readDownloadQueueFile(ctx, downloadQueuePath())
	if err != nil {
		return nil, err
	}
	var tasks []contract.DownloadTask
	if json.Unmarshal(raw, &tasks) != nil || tasks == nil {
		return nil, invalidDownloadQueue
	}
	return tasks, nil
}
func (q *desktopQueue) change(ctx context.Context, path string, a map[string]string, out any) error {
	op, id, value := a["action"], a["id"], a["value"]
	// 弹窗只访问独立的确认状态，无需等待文件导出或队列写入。
	if op == "duplicate" || op == "confirm" || op == "decline" {
		q.prompt.Lock()
		defer q.prompt.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if op == "duplicate" {
			return desktopReply(out, q.duplicate)
		}
		if id == "" || id != q.duplicate.ID || q.answer == nil {
			return staleDownloadQueue
		}
		q.answer <- op == "confirm"
		q.answer = nil
		q.duplicate = downloadDuplicate{}
		return nil
	}
	q.Lock()
	defer q.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := q.init(ctx); err != nil {
		return err
	}
	d, err := readDownloadState(ctx, false)
	if err != nil {
		return err
	}
	quality := d.prefs.String("download_quality")
	if quality == "" {
		quality = "320k"
	}
	if path == "/library/download-enqueue" {
		t, err := desktopTrack(ctx, a["songId"])
		if err != nil {
			return err
		}
		key, err := randomLocalSourceID()
		if err != nil {
			return err
		}
		task := contract.DownloadTask{Id: key, Status: "WAITING", Quality: quality, Warnings: []string{}, Track: contract.DownloadTrack{Id: t.ID, SourceId: t.SourceID, Reference: t.Path, Title: t.Title, Artist: &t.Artist, Album: &t.Album, DurationMs: t.DurationMS, CoverUri: &t.CoverURI}}
		raw, err := json.Marshal(task)
		if err != nil {
			return err
		}
		req := downloadFileRequest{Cmd: "insert", Task: raw}
		tasks, err := desktopTasks(ctx)
		if err != nil {
			return err
		}
		for _, old := range tasks {
			if old.Track.Id == t.ID && old.Status == "COMPLETED" {
				req.Previous = &old.Id
			}
		}
		v, err := editDownloadQueue(ctx, req)
		if err != nil {
			return err
		}
		return desktopReply(out, v)
	}
	req := contract.QueueTransition{Cmd: op}
	if id != "" {
		req.Id = &id
	}
	expected := map[string]string{}
	switch op {
	case "startBatch", "favoriteBatch":
		req.Cmd = "start"
		req.Target, err = desktopTarget(d, "")
		if err != nil {
			return err
		}
		if op == "favoriteBatch" {
			f := downloadFileRequest{Cmd: "favorites", Quality: &quality}
			prefs, err := preferences.Load(filepath.Join(appDataDirectory(), "muses_settings.preferences_pb"), "favorite_songs_v1")
			if err != nil {
				return err
			}
			if json.Unmarshal([]byte(value), &f.Plan) != nil || json.Unmarshal([]byte(prefs.String("favorite_songs_v1")), &f.Favorites) != nil {
				return invalidDownloadQueue
			}
			v, err := editDownloadQueue(ctx, f)
			if err != nil {
				return err
			}
			accepted := v.(contract.FavoriteQueueResult).Accepted
			if accepted == nil {
				return desktopReply(out, map[string]int{"started": -1})
			}
			expected = *accepted
		} else if json.Unmarshal([]byte(value), &expected) != nil {
			return invalidDownloadQueue
		}
		tasks, err := desktopTasks(ctx)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			if _, ok := expected[t.Id]; ok {
				req.Ids = append(req.Ids, t.Id)
			}
		}
		req.Expected = &expected
	case "pause", "remove":
	case "target", "quality":
		req.Cmd = "configure"
		if op == "quality" {
			if !slices.Contains(playbackQualityKeys, value) {
				return invalidDownloadQueue
			}
			req.Quality = &value
		} else {
			req.Target, err = desktopTarget(d, value)
			if err != nil {
				return err
			}
		}
	case "retryScrapeBatch", "retryScrapeUpload", "exportScrapeUpload":
		return pendingAction(ctx, op, id, value, d)
	case "export":
		tasks, err := desktopTasks(ctx)
		if err != nil {
			return err
		}
		for _, task := range tasks {
			if task.Id == id && task.Status == "PENDING_UPLOAD" {
				_, err = exportDesktopAudio(ctx, task, d)
				return err
			}
		}
		return staleDownloadQueue
	default:
		return errors.New("无法执行下载操作")
	}
	r := downloadFileRequest{Session: "desktop", Request: req}
	result, err := q.scheduler.dispatch(ctx, r)
	if err != nil {
		return err
	}
	if result.StopToken != nil {
		if q.cancel != nil {
			q.cancel()
			<-q.done
		}
		r.Request.StopToken = result.StopToken
		if _, err = q.scheduler.dispatch(ctx, r); err != nil {
			return err
		}
	}
	if result.Launch {
		go q.run()
	}
	if op == "favoriteBatch" {
		return desktopReply(out, map[string]int{"started": len(req.Ids)})
	}
	return nil
}
