package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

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
