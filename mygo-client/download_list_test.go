package main

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func BenchmarkDownloadQueueProgress(b *testing.B) {
	q := downloadQueue{Tasks: make([]downloadTask, 2000)}
	for i := range q.Tasks {
		q.Tasks[i] = downloadTask{ID: fmt.Sprint(i), Status: "COMPLETED"}
	}
	q.Tasks[0] = downloadTask{ID: "0", Status: "DOWNLOADING", Active: true}
	model := makeDownloadList(q)
	q.Tasks = slices.Clone(q.Tasks)
	q.Tasks[0].Bytes++
	b.Run("重建", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			makeDownloadList(q)
		}
	})
	b.Run("复用", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			model.next(q)
		}
	})
	next := model.next(q)
	b.Run("界面逐行比较", func(b *testing.B) {
		for b.Loop() {
			if !slices.Equal(model.rows, next.rows) {
				b.Fatal("进度刷新改变了行顺序")
			}
		}
	})
	b.Run("界面识别共享行", func(b *testing.B) {
		for b.Loop() {
			if !sameDownloadRows(model.rows, next.rows) {
				b.Fatal("未识别相同行")
			}
		}
	})
}

func TestDownloadFeedRowEquality(t *testing.T) {
	rows := []downloadListRow{
		{key: downloadRowKey{"group", "待处理"}, count: 2},
		{key: downloadRowKey{"task", "a"}},
		{key: downloadRowKey{"task", "b"}},
	}
	if !sameDownloadRows(nil, rows[:0]) || !sameDownloadRows(rows, rows) || !sameDownloadRows(rows, slices.Clone(rows)) {
		t.Fatal("相同列表不应触发重新布局")
	}
	reordered := slices.Clone(rows)
	slices.Reverse(reordered[1:])
	changed := slices.Clone(rows)
	changed[0].count++
	if sameDownloadRows(rows, rows[:2]) || sameDownloadRows(rows, reordered) || sameDownloadRows(rows, changed) {
		t.Fatal("任务增删、排序或分组数量变化必须更新列表")
	}
}

func TestDownloadFeedReusesStableIndex(t *testing.T) {
	q := downloadQueue{Tasks: []downloadTask{{ID: "a", Active: true}, {ID: "b", Status: "WAITING"}},
		ScrapeUploads: []pendingScrapeUpload{{ID: "u"}}}
	m := makeDownloadList(q)
	q.Tasks = slices.Clone(q.Tasks)
	q.ScrapeUploads = slices.Clone(q.ScrapeUploads)
	if m.next(q) != m {
		t.Fatal("相同快照不应触发列表刷新")
	}
	q.Tasks[0].Bytes = 321
	q.Tasks[1].Title = "新标题"
	next := m.next(q)
	if &next.rows[0] != &m.rows[0] || next.task("a").Bytes != 321 || next.task("b").Title != "新标题" || m.task("a").Bytes != 0 {
		t.Fatal("进度更新应复用行索引并保留旧快照")
	}
	for _, change := range []func(*downloadQueue){
		func(q *downloadQueue) { slices.Reverse(q.Tasks) },
		func(q *downloadQueue) { q.Tasks[1].Status = "PENDING_UPLOAD" },
		func(q *downloadQueue) { q.Tasks[0].Active = false },
		func(q *downloadQueue) { q.Tasks = q.Tasks[:1] },
		func(q *downloadQueue) { q.ScrapeUploads[0].ID = "v" },
		func(q *downloadQueue) { q.ScrapeUploading = "u" },
		func(q *downloadQueue) { q.MissingFavorites++ },
		func(q *downloadQueue) { q.Message = "完成" },
	} {
		updated := q
		updated.Tasks = slices.Clone(q.Tasks)
		updated.ScrapeUploads = slices.Clone(q.ScrapeUploads)
		change(&updated)
		if !reflect.DeepEqual(next.next(updated), makeDownloadList(updated)) {
			t.Fatalf("增量刷新与重建结果不一致 %+v", updated)
		}
	}
}

func TestDownloadListGrouping(t *testing.T) {
	q := downloadQueue{
		Tasks: []downloadTask{
			{ID: "done", Status: "COMPLETED"},
			{ID: "same", Status: "PENDING_UPLOAD"},
			{ID: "active", Active: true, Status: "DOWNLOADING"},
			{ID: "waiting", Status: "WAITING"},
		},
		ScrapeUploads:    []pendingScrapeUpload{{ID: "same", Title: "待补传文件"}},
		MissingFavorites: 3,
	}
	m := makeDownloadList(q)
	var keys []downloadRowKey
	for _, row := range m.rows {
		keys = append(keys, row.key)
	}
	expected := []downloadRowKey{{"header", ""}, {"upload", "same"}, {"group", "进行中"}, {"task", "active"}, {"group", "待处理"}, {"task", "same"}, {"task", "waiting"}, {"group", "已完成"}, {"task", "done"}}
	if !slices.Equal(keys, expected) || m.header.total != 5 || m.header.pendingUploads != 2 || !m.header.active || m.header.missingFavorites != 3 {
		t.Fatal(keys, m.header)
	}
	if m.upload("same").Title != "待补传文件" || m.task("same").Status != "PENDING_UPLOAD" {
		t.Fatal("补传和下载编号冲突")
	}
	if m.task("removed").ID != "" || m.upload("removed").ID != "" {
		t.Fatal("已删除任务仍可见")
	}
}

func TestDownloadFeedSheetTracksMetadata(t *testing.T) {
	task := downloadTask{ID: "a", Title: "原始标题", Active: true, Status: "DOWNLOADING"}
	queue := func() downloadQueue { return downloadQueue{Tasks: []downloadTask{task}} }
	model := ui.NewSignal(makeDownloadList(queue()))
	selected := ui.NewSignal(task.ID)
	tt := ui.NewTester(func() {
		downloadTaskSheet(model.Get, selected, ui.NewSet[string](), func() bool { return false },
			func(string, string, string) { t.Fatal("刷新不应触发下载操作") }, readDownloadPreferences)
	}, 420, 600)
	defer checkAndCloseUI(t, tt)
	tt.Advance(300 * time.Millisecond)
	if !tt.HasExactText(task.Title) {
		t.Fatal("下载操作面板未显示标题", tt.Texts())
	}
	before := tt.Stats().Made
	task.Bytes = 512
	model.Set(model.Peek().next(queue()))
	tt.Frame()
	if tt.Stats().Made != before {
		t.Fatal("进度变化不应重建下载操作面板")
	}
	task.Title, task.Artist, task.Album = "更新标题", "歌手", "专辑"
	model.Set(model.Peek().next(queue()))
	tt.Frame()
	if !tt.HasExactText(task.Title) || !tt.HasExactText("歌手 - 专辑") || tt.HasExactText("原始标题") {
		t.Fatal("下载操作面板未同步最新曲目信息", tt.Texts())
	}
	model.Set(model.Peek().next(downloadQueue{}))
	tt.Advance(300 * time.Millisecond)
	if selected.Peek() != "" || tt.HasExactText(task.Title) {
		t.Fatal("移除任务后应关闭操作面板")
	}
}

func TestDownloadFeedSheetCancelsUnavailableOptions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		task := downloadTask{ID: "a", Title: "测试任务", Status: "WAITING"}
		queue := func() downloadQueue { return downloadQueue{Tasks: []downloadTask{task}} }
		model := ui.NewSignal(makeDownloadList(queue()))
		selected := ui.NewSignal(task.ID)
		var requests atomic.Int32
		var canceled atomic.Int32
		tt := ui.NewTester(func() {
			downloadTaskSheet(model.Get, selected, ui.NewSet[string](), func() bool { return false },
				func(string, string, string) { t.Fatal("状态变化不应提交下载操作") },
				func(ctx context.Context, _ string) (downloadPreferences, error) {
					requests.Add(1)
					<-ctx.Done()
					canceled.Add(1)
					return downloadPreferences{}, ctx.Err()
				})
		}, 420, 600)
		defer checkAndCloseUI(t, tt)
		tt.Advance(300 * time.Millisecond)
		for i, label := range []string{"更改下载品质", "更改保存位置"} {
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			flushUI(tt)
			if requests.Load() != int32(i+1) {
				t.Fatal("未加载配置项")
			}
			if i == 0 {
				task.HasLocalAudio = true
			} else {
				task.Active = true
			}
			model.Set(model.Peek().next(queue()))
			flushUI(tt)
			if canceled.Load() != requests.Load() || selected.Peek() != task.ID || !tt.HasExactText("移出队列") {
				t.Fatalf("%s 不再可用时应取消读取并返回操作面板，实际 %v", label, tt.Texts())
			}
		}
	})
}

func TestDownloadListProgressAndCoverLifetime(t *testing.T) {
	q := downloadQueue{}
	for i := range 2000 {
		title := fmt.Sprintf("队列歌曲 %04d", i)
		q.Tasks = append(q.Tasks, downloadTask{Title: title, ID: title, CoverID: title, Status: "WAITING", Quality: "无损"})
	}
	first := &q.Tasks[0]
	first.Active = true
	first.Status = "DOWNLOADING"
	first.TotalBytes = 1024
	first.Bytes = 256
	var model *ui.Signal[*downloadListModel]
	var calls, started atomic.Int32
	requested := make(chan context.Context, 4)
	cover := func(ctx context.Context, id string) (*ui.Bitmap, error) {
		started.Add(1)
		if id == "队列歌曲 0000" {
			calls.Add(1)
			select {
			case requested <- ctx:
			case <-ctx.Done():
			}
			<-ctx.Done()
		}
		return nil, nil
	}
	var action, taskID string
	no := func() bool { return false }
	tt := ui.NewTester(func() {
		model = ui.NewSignal(makeDownloadList(q))
		expanded := ui.NewSet[string]()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			downloadQueueContent(model.Get, func() string { return "" }, expanded, no, no, func(op, id string) { action, taskID = op, id }, func(string) {}, cover)
		})
	}, 640, 720)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	var firstRequest context.Context
	select {
	case firstRequest = <-requested:
	case <-time.After(2 * time.Second):
		t.Fatal("没有加载首行封面")
	}
	if !tt.HasExactText("256 B / 1.0 KB · 25%") || tt.HasExactText("队列歌曲 1999") || len(tt.Texts()) > 300 {
		t.Fatalf("列表显示异常，共 %d 个文本", len(tt.Texts()))
	}
	if err := tt.Click("查看 队列歌曲 0000 的下载详情"); err != nil {
		t.Fatal(err)
	}
	next := q
	next.Tasks = slices.Clone(q.Tasks)
	next.Tasks[0].Bytes = 768
	model.Set(model.Peek().next(next))
	tt.Frame()
	if !tt.HasExactText("768 B / 1.0 KB · 75%") || !tt.HasExactText("所选：无损") {
		t.Fatal(tt.Texts())
	}
	if firstRequest.Err() != nil || calls.Load() != 1 || started.Load() > 50 {
		t.Fatal("刷新进度不应重载封面或加载全部任务", calls.Load(), started.Load())
	}
	if err := tt.Click("暂停 队列歌曲 0000"); err != nil || action != "pause" || taskID != first.ID {
		t.Fatal(action, taskID, err)
	}
	next.Tasks = next.Tasks[1:]
	model.Set(model.Peek().next(next))
	tt.Frame()
	select {
	case <-firstRequest.Done():
	case <-time.After(time.Second):
		t.Fatal("移除任务后未取消封面请求")
	}
	if tt.HasExactText(first.Title) {
		t.Fatal("已删除任务残留")
	}
}

func TestDownloadFeedCancelsObsoleteLoads(t *testing.T) {
	var visible *ui.Signal[bool]
	var feed downloadFeed
	requests := make(chan context.Context, 4)
	tt := ui.NewTester(func() {
		visible = ui.NewSignal(true)
		ui.DynamicOn(visible.Get, func(show bool) {
			if !show {
				return
			}
			feed = newDownloadFeed(func() bool { return false }, func(ctx context.Context) (downloadQueue, error) {
				select {
				case requests <- ctx:
				case <-ctx.Done():
				}
				<-ctx.Done()
				return downloadQueue{}, ctx.Err()
			})
		})
	}, 420, 600)
	defer checkAndCloseUI(t, tt)
	get := func() context.Context {
		t.Helper()
		select {
		case ctx := <-requests:
			return ctx
		case <-time.After(time.Second):
			t.Fatal("没有开始读取")
		}
		return nil
	}
	tt.Frame()
	first := get()
	feed.refresh()
	tt.Frame()
	second := get()
	if first.Err() != context.Canceled || second.Err() != nil {
		t.Fatal("刷新没有替换旧请求")
	}
	visible.Set(false)
	tt.Frame()
	if second.Err() != context.Canceled {
		t.Fatal("离开页面没有取消读取")
	}
	tt.Advance(time.Minute)
	if len(requests) != 0 {
		t.Fatal("退出后仍发起请求")
	}
}

func TestDownloadFeedRetriesKeepLastSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		var feed downloadFeed
		tt := ui.NewTester(func() {
			feed = newDownloadFeed(func() bool { return false }, func(context.Context) (downloadQueue, error) {
				n := calls.Add(1)
				if n == 2 || n == 3 {
					return downloadQueue{}, fmt.Errorf("队列暂时不可用")
				}
				return downloadQueue{Tasks: []downloadTask{{ID: "keep", Title: fmt.Sprintf("版本 %d", n)}}}, nil
			})
		}, 420, 600)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		if feed.model.Peek() == nil {
			t.Fatal("下载队列更新异常", calls.Load(), feed.loadError.Peek())
		}
		first := feed.model.Peek()
		tt.Advance(13 * time.Second)
		flushUI(tt)
		if calls.Load() != 2 || feed.loadError.Peek() == "" {
			t.Fatal("下载队列更新异常", calls.Load(), feed.loadError.Peek())
		}
		if feed.model.Peek() != first {
			t.Fatal("读取失败时不应清空任务")
		}
		// 手动刷新仍然返回相同错误，随后应再次自动重试。
		feed.refresh()
		flushUI(tt)
		if calls.Load() != 3 || feed.refreshing.Peek() {
			t.Fatal("下载队列更新异常", calls.Load(), feed.loadError.Peek())
		}
		if feed.model.Peek() != first || feed.loadError.Peek() == "" {
			t.Fatal("重复失败后丢失旧快照或错误信息")
		}
		tt.Advance(5 * time.Second)
		flushUI(tt)
		if feed.model.Peek() == first {
			t.Fatal("下载队列更新异常", calls.Load(), feed.loadError.Peek())
		}
		if feed.loadError.Peek() != "" || feed.model.Peek().task("keep").Title != "版本 4" {
			t.Fatal("重试成功后未恢复")
		}
	})
}
