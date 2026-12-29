package main

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestStatisticsViewMonthlyLimits(t *testing.T) {
	month := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	data := ui.NewSignalFunc(playStatistics{Days: map[string]dailyStatistics{
		"2026-12-01": {ListenMS: math.MaxInt64 - 1, PlayCount: math.MaxInt32 - 1},
		"2026-12-02": {ListenMS: 60000, PlayCount: 2},
	}}, nil)
	tt := ui.NewTester(func() {
		statisticsContent(data.Get, ui.NewSignal(month), ui.NewSignal(month), func() string { return "" })
	}, 600, 1400)
	defer checkAndCloseUI(t, tt)
	check := func(labels ...string) {
		t.Helper()
		tt.Frame()
		for _, label := range labels {
			if _, ok := tt.Find(label); !ok {
				t.Errorf("月度汇总未显示 %s", label)
			}
		}
	}
	check("2 天", listenDuration(math.MaxInt64), "2147483647 次")
	data.Set(playStatistics{Days: map[string]dailyStatistics{
		"2026-12-02": {ListenMS: 60000, PlayCount: 2},
	}})
	check("1 天", "1 分钟", "2 次")
}

func TestStatisticsViewUpdatesWithoutLosingFocus(t *testing.T) {
	march := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)
	month := ui.NewSignal(march)
	playing := ui.NewSignal("one")
	data := playStatistics{
		EarliestMonth: "2024-02", TotalPlayCount: 5, TotalListenMS: 180000,
		Days:     map[string]dailyStatistics{"2024-02-29": {ListenMS: 60000, PlayCount: 2}, "2024-03-01": {ListenMS: 120000, PlayCount: 3}},
		TopSongs: []rankedSong{{SongID: "one", Title: "歌曲一", PlayCount: 3}},
	}
	stats := ui.NewSignalFunc(data, nil)
	tt := ui.NewTester(func() {
		statisticsContent(stats.Get, ui.NewSignal(march), month, playing.Get)
	}, 420, 1400)
	defer checkAndCloseUI(t, tt)
	check := func(labels ...string) {
		t.Helper()
		tt.Frame()
		for _, label := range labels {
			if _, ok := tt.Find(label); !ok {
				t.Fatalf("未找到 %s", label)
			}
		}
	}
	check("2024 年 3 月", "1 天", "2 分钟", "5 次", "歌曲一")
	if err := tt.Focus("上个月"); err != nil {
		t.Fatal(err)
	}
	data.TotalListenMS = 300000
	data.TotalPlayCount = 6
	data.Days = map[string]dailyStatistics{"2024-02-29": {ListenMS: 60000, PlayCount: 2}, "2024-03-01": {ListenMS: 120000, PlayCount: 3}, "2024-03-02": {ListenMS: 120000, PlayCount: 1}}
	stats.Set(data)
	check("2 天", "4 分钟", "5 分钟", "6 次", "歌曲一", "2 日，听歌 2 分钟，播放 1 次")
	if !tt.Focused("上个月") {
		t.Fatal("更新统计后丢失月份按钮焦点")
	}
	if err := tt.Click("上个月"); err != nil {
		t.Fatal(err)
	}
	check("2024 年 2 月", "1 分钟", "2 次", "29 日，听歌 1 分钟，播放 2 次")
	data.TopSongs = []rankedSong{{SongID: "two", Title: "歌曲二", PlayCount: 4}}
	stats.Set(data)
	check("歌曲二", "2024 年 2 月", "1 分钟")
	if _, ok := tt.Find("歌曲一"); ok {
		t.Fatal("仍显示旧排行")
	}
}
