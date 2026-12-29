package main

import (
	"fmt"
	"slices"
	"time"
)

func (q downloadQueue) running() bool {
	return q.ScrapeScheduled || slices.ContainsFunc(q.Tasks, func(task downloadTask) bool { return task.Active })
}

func (q downloadQueue) pollDelay(failed bool) time.Duration {
	if failed {
		return 4 * time.Second
	}
	if q.running() || q.ScrapeUploading != "" {
		return 2 * time.Second
	}
	return 12 * time.Second
}

type downloadTask struct {
	ID, Title, Artist, Album, Status, Error, Location string
	SongID, CoverID                                   string
	TargetKey, TargetLabel, StatusDetail              string
	QualityKey, Quality, RequestedQuality             string
	ActualQuality, Warnings, QualityWarning           string
	HasLocalAudio, TargetUnavailable                  bool
	Active                                            bool
	Bytes, TotalBytes                                 int64
}

// 列表操作和任务面板只依赖任务信息，字节数由进度控件单独订阅。
func (t downloadTask) withoutProgress() downloadTask {
	t.Bytes, t.TotalBytes = 0, 0
	return t
}

type pendingScrapeUpload struct {
	ID, Title, SourceID, Source, Error string
	Queued, Uploading                  bool
}

type downloadQueue struct {
	Tasks            []downloadTask
	MissingFavorites int
	Message          string
	ScrapeScheduled  bool
	ScrapeUploading  string
	ScrapeUploads    []pendingScrapeUpload
}

func downloadBytes(n int64) string {
	units := [...]string{"B", "KB", "MB", "GB", "TB"}
	value := float64(n)
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

type downloadListHeader struct {
	total, missingFavorites, pendingUploads int
	active, pending, uploading              bool
}
type downloadRowKey struct{ kind, id string }
type downloadListRow struct {
	key   downloadRowKey
	count int
}

// 每个快照在后台建立索引。列表只跟踪顺序和分组，传输进度由可见行按编号读取。
type downloadListModel struct {
	queue          downloadQueue
	rows           []downloadListRow
	header         downloadListHeader
	tasks, uploads map[string]int
}

// 轮询只改变进度或文案时，沿用上一份只读行顺序和编号索引。
func (m *downloadListModel) next(q downloadQueue) *downloadListModel {
	if m == nil || len(m.queue.Tasks) != len(q.Tasks) ||
		!slices.Equal(m.queue.ScrapeUploads, q.ScrapeUploads) ||
		m.queue.ScrapeScheduled != q.ScrapeScheduled || m.queue.ScrapeUploading != q.ScrapeUploading ||
		m.queue.MissingFavorites != q.MissingFavorites {
		return makeDownloadList(q)
	}
	changed := m.queue.Message != q.Message
	for i := range q.Tasks {
		old, task := &m.queue.Tasks[i], &q.Tasks[i]
		if old.ID != task.ID || old.Status != task.Status || old.Active != task.Active {
			return makeDownloadList(q)
		}
		changed = changed || *old != *task
	}
	if !changed {
		return m
	}
	next := *m
	next.queue = q
	return &next
}

func makeDownloadList(q downloadQueue) *downloadListModel {
	m := &downloadListModel{
		queue: q,
		header: downloadListHeader{
			total:            len(q.Tasks) + len(q.ScrapeUploads),
			missingFavorites: q.MissingFavorites,
			pendingUploads:   len(q.ScrapeUploads),
			active:           q.ScrapeScheduled,
			uploading:        q.ScrapeUploading != "",
		},
		rows:  make([]downloadListRow, 0, 5+len(q.Tasks)+len(q.ScrapeUploads)),
		tasks: make(map[string]int, len(q.Tasks)), uploads: make(map[string]int, len(q.ScrapeUploads)),
	}
	add := func(kind, id string, count int) {
		m.rows = append(m.rows, downloadListRow{downloadRowKey{kind, id}, count})
	}
	add("header", "", 0)
	for i, t := range q.ScrapeUploads {
		m.uploads[t.ID] = i
		add("upload", t.ID, 0)
	}
	if m.header.total == 0 {
		add("empty", "", 0)
	}
	var groups [3][]string
	for i, t := range q.Tasks {
		m.tasks[t.ID] = i
		if t.Status == "PENDING_UPLOAD" {
			m.header.pendingUploads++
		}
		if t.Status != "COMPLETED" {
			m.header.pending = true
		}
		group := 1
		if t.Active {
			group = 0
			m.header.active = true
		} else if t.Status == "COMPLETED" {
			group = 2
		}
		groups[group] = append(groups[group], t.ID)
	}
	for i, title := range []string{"进行中", "待处理", "已完成"} {
		if len(groups[i]) == 0 {
			continue
		}
		add("group", title, len(groups[i]))
		for _, id := range groups[i] {
			add("task", id, 0)
		}
	}
	return m
}

func (m *downloadListModel) task(id string) downloadTask {
	if i, ok := m.tasks[id]; ok {
		return m.queue.Tasks[i]
	}
	return downloadTask{}
}
func (m *downloadListModel) upload(id string) pendingScrapeUpload {
	if i, ok := m.uploads[id]; ok {
		return m.queue.ScrapeUploads[i]
	}
	return pendingScrapeUpload{}
}

type downloadProgressText struct {
	amount, label string
	fraction      float64
}

func (t downloadTask) progress() downloadProgressText {
	p := downloadProgressText{fraction: -1}
	known := t.TotalBytes > 0 && t.Status != "PREPARING" && t.Status != "METADATA" && !(t.Status == "UPLOADING" && t.StatusDetail != "")
	if known {
		p.fraction = progressFraction(t.Bytes, t.TotalBytes)
		p.label = fmt.Sprintf("进度 %d%%", int(p.fraction*100))
	}
	if t.Bytes > 0 {
		p.amount = downloadBytes(t.Bytes)
		if t.TotalBytes > 0 {
			p.amount += " / " + downloadBytes(t.TotalBytes)
		}
		if t.Active && known {
			p.amount += fmt.Sprintf(" · %d%%", int(p.fraction*100))
		}
	}
	return p
}
