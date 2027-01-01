package main

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// 在指定的检查点取消，避免依赖机器速度或真实定时器。
type historyCancelContext struct {
	context.Context
	cancel    context.CancelFunc
	remaining int
}

func (c *historyCancelContext) Err() error {
	c.remaining--
	if c.remaining == 0 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestHistoryListCancelDecode(t *testing.T) {
	const input = `{"entries":[{"songId":"a","title":"甲","playedAt":"1"},{"songId":"b","title":"乙","playedAt":2},{"songId":"c","title":"丙","playedAt":3}]}`
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx := &historyCancelContext{Context: parent, cancel: cancel, remaining: 3}
	if rows, err := decodeRecent(ctx, input); err != context.Canceled || rows != nil {
		t.Fatalf("解析中取消应丢弃部分记录，得到 %v %v", rows, err)
	}
	if rows, err := decodeRecent(parent, "{"); err != context.Canceled || rows != nil {
		t.Fatal("已取消仍尝试解析损坏的数据", rows, err)
	}
	if rows, err := decodeRecent(t.Context(), input); err != nil || len(rows) != 3 || rows[0].PlayedAt != 1 || rows[1].PlayedAt != 2 {
		t.Fatal("新请求应独立读取全部记录", rows, err)
	}
}

func TestHistoryListCancelBeforeGrouping(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rev, snapshot, err := readHistory(ctx, "", time.Now, func(context.Context, string) (string, []historyEntry, error) {
		cancel()
		return "旧版本", []historyEntry{{Song: song{ID: "a"}}}, nil
	})
	if err != context.Canceled || snapshot != nil || rev != "" {
		t.Fatal("已取消的读取仍构建了历史列表", rev, snapshot, err)
	}
}

func BenchmarkHistoryRows(b *testing.B) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.FixedZone("北京时间", 8*3600))
	entries := make([]historyEntry, 2000)
	for i := range entries {
		entries[i] = historyEntry{Song: song{ID: strconv.Itoa(i)}, PlayedAt: now.Add(-time.Duration(i) * time.Hour).UnixMilli()}
	}
	b.ReportAllocs()
	for b.Loop() {
		historyRows(entries, now)
	}
}

func TestHistoryListLocalDayBoundaries(t *testing.T) {
	now := time.Date(2027, 1, 1, 23, 59, 0, 0, time.FixedZone("北京时间", 8*3600))
	entries := []historyEntry{}
	for i, delta := range []time.Duration{0, -23*time.Hour - 59*time.Minute, -24 * time.Hour, -48 * time.Hour} {
		entries = append(entries, historyEntry{Song: song{ID: strconv.Itoa(i)}, PlayedAt: now.Add(delta).UnixMilli()})
	}
	data := historyRows(entries, now)
	var keys []historyKey
	for _, row := range data.rows {
		keys = append(keys, row.key())
	}
	if !slices.Equal(keys, []historyKey{{"2027-01-01", true}, {"0", false}, {"1", false}, {"2026-12-31", true}, {"2", false}, {"2026-12-30", true}, {"3", false}}) ||
		!slices.Equal(data.queue, []string{"0", "1", "2", "3"}) || data.rows[0].heading != "今天 · 2 首" || data.rows[3].heading != "昨天 · 1 首" {
		t.Fatal(keys, data.queue, data.rows)
	}
}

func TestHistoryListRollsOverWithoutNewPlays(t *testing.T) {
	at := time.Date(2026, 12, 31, 23, 59, 59, 0, time.FixedZone("北京时间", 8*3600))
	entry := historyEntry{Song: song{ID: "甲"}, PlayedAt: at.UnixMilli()}
	now := func() time.Time { return at }
	load := func(_ context.Context, after string) (string, []historyEntry, error) {
		switch after {
		case "":
			return "版本", []historyEntry{entry}, nil
		case "版本":
			at = at.Add(2 * time.Second)
			return after, nil, nil
		default:
			t.Fatalf("日期标记不应传给存储层 %q", after)
			return "", nil, nil
		}
	}
	first, data, err := readHistory(t.Context(), "", now, load)
	if err != nil || data == nil || len(data.rows) != 2 || data.rows[0].heading != "今天 · 1 首" {
		t.Fatal("首次读取未显示今天的记录", data, err)
	}
	same, unchanged, err := readHistory(t.Context(), first, now, load)
	if err != nil || same != first || unchanged != nil {
		t.Fatal("等待期间没有新记录，不应清空原列表")
	}
	next, updated, err := readHistory(t.Context(), same, now, load)
	if err != nil || next == first || updated == nil || len(updated.rows) != 2 ||
		updated.rows[0].heading != "昨天 · 1 首" || !slices.Equal(updated.queue, data.queue) {
		t.Fatal("跨年后应更新日期标题并保留原队列", updated, err)
	}
}

func TestHistoryListKeepsFocusAndPlaysLatestQueue(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.Local)
	entry := func(id string, ago time.Duration) historyEntry {
		return historyEntry{Song: song{ID: id, Title: "歌曲" + id}, PlayedAt: now.Add(-ago).UnixMilli()}
	}
	a, b, c := entry("甲", time.Hour), entry("乙", 24*time.Hour), entry("丙", 0)
	initial := historyRows([]historyEntry{a, b}, now)
	updated := historyRows([]historyEntry{c, a, b}, now)
	if initial.rows[1] != updated.rows[2] {
		t.Fatal("队列变化不应改变已有歌曲行")
	}
	data := ui.NewSignal(initial)
	v := &screen{busy: ui.NewSignal(false), player: ui.NewSignalFunc(state{}, nil), trackCommandPending: ui.NewSignal(false), requests: make(chan command, 1)}
	tt := ui.NewTester(func() { v.historyList(data, ui.NewScrollState()) }, 420, 640)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	if err := tt.Focus("歌曲甲"); err != nil {
		t.Fatal(err)
	}
	data.Set(updated)
	tt.Frame()
	if !tt.Focused("歌曲甲") {
		t.Fatal("新增记录后歌曲行丢失焦点")
	}
	if _, ok := tt.Find("今天 · 2 首"); !ok {
		t.Fatal("日期分组未更新")
	}
	if err := tt.Click("歌曲甲"); err != nil {
		t.Fatal(err)
	}
	select {
	case cmd := <-v.requests:
		body := cmd.body.(map[string]any)
		if cmd.path != "/player/play" || body["songId"] != "甲" || body["scope"] != "history" || !slices.Equal(body["songIds"].([]string), []string{"丙", "甲", "乙"}) {
			t.Fatal("点击已有行未使用最新队列", cmd)
		}
	default:
		t.Fatal("未提交播放请求")
	}
}

func TestHistoryListDateID(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	data := historyRows([]historyEntry{{Song: song{ID: "2027-01-01"}, PlayedAt: now.UnixMilli()}}, now)
	if data.rows[0].key() == data.rows[1].key() {
		t.Fatal("日期和同名歌曲行冲突")
	}
}
