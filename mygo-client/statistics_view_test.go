package main

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestStatisticsViewKeepsRowsOnCountChange(t *testing.T) {
	month := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	a := rankedSong{SongID: "a", Title: "甲", PlayCount: 8}
	b := rankedSong{SongID: "b", Title: "乙", PlayCount: 5}
	data := ui.NewSignalFunc(playStatistics{TopSongs: []rankedSong{a, b}}, nil)
	reads := 0
	tt := ui.NewTester(func() {
		statisticsContent(data.Get, ui.NewSignal(month), ui.NewSignal(month), func() string {
			reads++
			return ""
		})
	}, 420, 1400)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	initial := reads
	update := func(songs ...rankedSong) {
		data.Set(playStatistics{TopSongs: songs})
		tt.Frame()
	}
	a.PlayCount++
	update(a, b)
	if _, ok := tt.Find("9 次"); !ok || initial == 0 || reads != initial {
		t.Fatalf("次数变化应只刷新次数，播放状态读取 %d → %d", initial, reads)
	}
	b.Title = "新标题"
	update(a, b)
	if _, ok := tt.Find("新标题"); !ok || reads <= initial || reads >= initial*2 {
		t.Fatal("标题变化应仅重建对应行", initial, reads)
	}
	before := reads
	b.PlayCount = 11
	update(b, a)
	first, ok := tt.Find("新标题")
	second, found := tt.Find("甲")
	if !ok || !found || first.Center().Y >= second.Center().Y || reads != before {
		t.Fatal("换位应移动原有歌曲行", before, reads)
	}
	if _, ok := tt.Find("11 次"); !ok {
		t.Fatal("换位后播放次数未更新")
	}
	update(b)
	if _, ok := tt.Find("甲"); ok {
		t.Fatal("缩短排行后仍显示旧歌曲")
	}
	if reads != before {
		t.Fatal("移除末行不应重建首行")
	}
	update(b, a)
	if _, ok := tt.Find("甲"); !ok || reads <= before || reads >= before+initial {
		t.Fatal("追加歌曲应仅创建新行", before, reads)
	}
	update()
	if _, ok := tt.Find("空空如也~"); !ok {
		t.Fatal("清空排行后未显示占位提示")
	}
}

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
