package main

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"
)

// 在临时应用目录重放 Media3 的事件，不依赖模拟器时钟。
func TestListeningTransitions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		events []listeningEvent
		ms     int64
		plays  int
	}{
		{"暂停期间不累计", []listeningEvent{{Action: "transition", Entry: &syncHistory{SongID: "a"}, Requested: true, Playing: true}, {Action: "state", ElapsedMS: 30000}, {Action: "state", ElapsedMS: 45000, Playing: true}, {Action: "flush", ElapsedMS: 105000}}, 90000, 1},
		{"连续节拍", []listeningEvent{{Action: "state", Playing: true}, {Action: "checkpoint", ElapsedMS: 20000}, {Action: "checkpoint", ElapsedMS: 40000}}, 40000, 0},
		{"切歌", []listeningEvent{{Action: "transition", Entry: &syncHistory{SongID: "a"}, Playing: true, Requested: true}, {Action: "transition", Entry: &syncHistory{SongID: "b"}, ElapsedMS: 10000, Playing: true, Requested: true}, {Action: "flush", ElapsedMS: 15000}}, 15000, 2},
		{"停止后重复结算", []listeningEvent{{Action: "state", Playing: true}, {Action: "state", ElapsedMS: 20000}, {Action: "state", ElapsedMS: 40000}, {Action: "flush", ElapsedMS: 60000}}, 20000, 0},
		{"恢复队列不增加次数", []listeningEvent{{Action: "transition", Entry: &syncHistory{SongID: "a"}}, {Action: "checkpoint", ElapsedMS: 30000}}, 0, 0},
		{"时钟回退不倒扣", []listeningEvent{{Action: "state", Playing: true, ElapsedMS: 50000}, {Action: "flush", ElapsedMS: 10000}}, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APPDATA", t.TempDir())
			var s listeningSession
			now := time.Now()
			for _, event := range tc.events {
				if err := s.apply(t.Context(), event, now); err != nil {
					t.Fatal(err)
				}
			}
			stats, err := loadStatistics(t.Context(), "")
			if err != nil || stats.TotalListenMS != tc.ms || stats.TotalPlayCount != tc.plays || stats.Days[now.Format("2006-01-02")].ListenMS != tc.ms || len(stats.TopSongs) != tc.plays {
				t.Fatal(stats, err)
			}
			if tc.plays == 2 && (stats.TopSongs[0].PlayCount != 1 || stats.TopSongs[1].PlayCount != 1) {
				t.Fatal(stats)
			}
		})
	}
}

func TestListeningMobileCallback(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	call := func(body string) string { return string(catalogDispatch(t.Context(), []byte(body), nil)) }
	revision := historyRevision.Load()
	for i := 0; i < 2; i++ {
		if result := call(`{"op":"listening","action":"transition","requested":true,"entry":{"songId":"online:wy:1","title":"测试","subtitle":"作者","onlineTrack":{"sourceId":"lx","path":"track","durationMs":223000}}}`); result != "true" {
			t.Fatal(result)
		}
	}
	var entries []syncHistory
	result := call(`{"op":"listening","action":"online","ids":["online:wy:1"]}`)
	if json.Unmarshal([]byte(result), &entries) != nil || len(entries) != 1 || entries[0].OnlineTrack == nil || entries[0].OnlineTrack.DurationMs != 223000 || historyRevision.Load() <= revision {
		t.Fatal(result)
	}
	if result := call(`{"op":"listening","action":"remove","ids":["online:wy:1"]}`); result != "true" {
		t.Fatal(result)
	}
	_, rows, err := loadRecent(t.Context(), "")
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	stats, err := loadStatistics(t.Context(), "")
	if err != nil || stats.TotalPlayCount != 2 || stats.TopSongs[0].PlayCount != 2 {
		t.Fatal(stats, err)
	}
}

func TestListeningHistoryNoCountLimit(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	now := time.Now()
	var rows []listeningEntry
	for i := 1; i <= 60; i++ {
		rows = append(rows, listeningEntry{SongID: fmt.Sprintf("s%03d", i), Title: "曲目", PlayedAt: now.UnixMilli() + int64(i)})
	}
	raw, _ := json.Marshal(map[string]any{"entries": rows})
	writePersonal(t, map[string]any{"recent_plays": string(raw)})
	_, entries, err := loadRecent(t.Context(), "")
	if err != nil || len(entries) != 60 || entries[0].Song.ID != "s060" || entries[59].Song.ID != "s001" {
		t.Fatal(entries, err)
	}
}

func TestSyncContributionSaturation(t *testing.T) {
	contribution := deviceStatistics{TotalListenMS: math.MaxInt64, TotalPlayCount: math.MaxInt32}
	result := mergeStatistics("", []deviceStatistics{contribution, contribution})
	if result.TotalListenMS != math.MaxInt64 || result.TotalPlayCount != math.MaxInt32 {
		t.Fatal(result)
	}
}
