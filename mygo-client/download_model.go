package main

import (
	"fmt"
	"time"
)

func (q downloadQueue) running() bool {
	if q.ScrapeScheduled {
		return true
	}
	for i := range q.Tasks {
		if q.Tasks[i].Active {
			return true
		}
	}
	return false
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

// 进度、文案和组内状态变化不改变行顺序，沿用上一份只读行和编号索引。
func (m *downloadListModel) next(q downloadQueue) *downloadListModel {
	if m == nil || len(m.queue.Tasks) != len(q.Tasks) ||
		len(m.queue.ScrapeUploads) != len(q.ScrapeUploads) {
		return makeDownloadList(q)
	}
	header := m.header
	header.missingFavorites = q.MissingFavorites
	header.uploading = q.ScrapeUploading != ""
	if m.queue.ScrapeScheduled != q.ScrapeScheduled {
		header.active = q.running()
	}
	changed := m.queue.Message != q.Message || m.queue.ScrapeUploading != q.ScrapeUploading ||
		m.queue.ScrapeScheduled != q.ScrapeScheduled || m.queue.MissingFavorites != q.MissingFavorites
	for i := range q.ScrapeUploads {
		if m.queue.ScrapeUploads[i].ID != q.ScrapeUploads[i].ID {
			return makeDownloadList(q)
		}
		changed = changed || m.queue.ScrapeUploads[i] != q.ScrapeUploads[i]
	}
	for i := range q.Tasks {
		old, task := &m.queue.Tasks[i], &q.Tasks[i]
		if old.ID != task.ID || old.Active != task.Active {
			return makeDownloadList(q)
		}
		if old.Status != task.Status {
			if old.Status == "COMPLETED" || task.Status == "COMPLETED" {
				return makeDownloadList(q)
			}
			if old.Status == "PENDING_UPLOAD" {
				header.pendingUploads--
			}
			if task.Status == "PENDING_UPLOAD" {
				header.pendingUploads++
			}
			changed = true
		}
		changed = changed || *old != *task
	}
	if !changed {
		return m
	}
	next := *m
	next.queue = q
	next.header = header
	return &next
}

func (t *downloadTask) group() int {
	if t.Active {
		return 0
	}
	if t.Status == "COMPLETED" {
		return 2
	}
	return 1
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
	// 先统计组大小，再按原队列顺序直接写入各组，省去三份临时编号切片。
	var counts, offsets [3]int
	for i := range q.Tasks {
		t := &q.Tasks[i]
		m.tasks[t.ID] = i
		if t.Status == "PENDING_UPLOAD" {
			m.header.pendingUploads++
		}
		if t.Status != "COMPLETED" {
			m.header.pending = true
		}
		counts[t.group()]++
	}
	m.header.active = m.header.active || counts[0] > 0
	for i, title := range []string{"进行中", "待处理", "已完成"} {
		if counts[i] == 0 {
			continue
		}
		add("group", title, counts[i])
		offsets[i] = len(m.rows)
		m.rows = m.rows[:len(m.rows)+counts[i]]
	}
	for i := range q.Tasks {
		t := &q.Tasks[i]
		group := t.group()
		m.rows[offsets[group]].key = downloadRowKey{"task", t.ID}
		offsets[group]++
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
