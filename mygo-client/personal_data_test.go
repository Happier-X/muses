package main

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"
)

func TestFavoriteAliases(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"甲／乙", "乙 feat. 甲", true}, {"甲＋乙", "乙、甲", true}, {"甲／乙", "甲", false},
		{"测试歌手（Example Artist）", "EXAMPLE ARTIST", true}, {"测试歌手", "Example Artist", false},
		{"Example Artist (测试歌手) / Example Artist", "Example Artist / 测试歌手", true},
		{"Example Artist (测试歌手) / Example Artist", "测试歌手 / 另一歌手", false},
		{"Band (Project)", "Band", false}, {"", "", false}, {"A.B.", "AB", true},
	} {
		if sameArtists(tc.a, tc.b) != tc.want || sameArtists(tc.b, tc.a) != tc.want {
			t.Errorf("歌手匹配不符 %v", tc)
		}
	}
	local := []song{{ID: "a", Title: "ＡＢＣ", Artist: "甲"}}
	online := []song{{ID: "b", Title: "abc", Artist: "甲"}, {ID: "c", Title: "abc (Live)", Artist: "甲"}, {ID: "d", Title: "abc (Live)", Artist: "甲"}, {ID: "a", Title: "其他"}, {ID: "e", Title: "abc"}}
	got := combineFavorites(local, online)
	if len(got) != 3 || got[0].ID != "a" || got[1].ID != "c" || got[2].ID != "e" {
		t.Fatal(got)
	}
}

func TestHistoryOrderAndRetention(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	cutoff := now.Add(-183 * 24 * time.Hour).UnixMilli()
	records := []recentRecord{{SongID: "a", PlayedAt: cutoff}, {SongID: "b", PlayedAt: cutoff - 1}, {SongID: "c", PlayedAt: cutoff}, {SongID: "a", Title: "新", HasCover: true, PlayedAt: now.UnixMilli()}}
	entries := recentEntries(records, now)
	if len(entries) != 2 || entries[0].Song.Title != "新" || !entries[0].Song.HasCover || entries[1].Song.ID != "c" {
		t.Fatal(entries)
	}
	data := historyRows(entries, now)
	if len(data.rows) != 4 || !slices.Equal(data.queue, []string{"a", "c"}) || data.rows[1].entry.Song.ID != "a" || data.rows[3].entry.Song.ID != "c" {
		t.Fatal(data)
	}
}

func TestStatisticsContributions(t *testing.T) {
	a := deviceStatistics{TotalListenMS: math.MaxInt64 - 1, TotalPlayCount: math.MaxInt32, Days: map[string]dailyStatistics{"2026-01-01": {ListenMS: 30, PlayCount: 1}}, Songs: []rankedSong{{SongID: "1", Title: "旧", PlayCount: 1}, {SongID: "2", Title: "A", PlayCount: 3}}}
	b := deviceStatistics{TotalListenMS: 12, TotalPlayCount: 2, Days: map[string]dailyStatistics{"2026-01-01": {ListenMS: 12, PlayCount: 2}}, Songs: []rankedSong{{SongID: "1", Title: "B", HasCover: true, PlayCount: 2}}}
	got := mergeStatistics("r", []deviceStatistics{a, b})
	if got.Revision != "r" || got.TotalListenMS != math.MaxInt64 || got.TotalPlayCount != math.MaxInt32 || got.Days["2026-01-01"] != (dailyStatistics{ListenMS: 42, PlayCount: 3}) || got.EarliestMonth != "2026-01" {
		t.Fatal(got)
	}
	if len(got.TopSongs) != 2 || got.TopSongs[0].Title != "A" || got.TopSongs[1].Title != "B" || got.TopSongs[1].PlayCount != 3 || !got.TopSongs[1].HasCover {
		t.Fatal(got.TopSongs)
	}
}

func TestStatisticsLimits(t *testing.T) {
	d := deviceStatistics{Days: map[string]dailyStatistics{}, TotalPlayCount: 4000}
	first := time.Date(2020, 1, 31, 0, 0, 0, 0, time.UTC)
	for i := range 1101 {
		d.Days[first.AddDate(0, 0, i).Format("2006-01-02")] = dailyStatistics{PlayCount: 1}
	}
	for i := range 301 {
		d.Songs = append(d.Songs, rankedSong{SongID: fmt.Sprint(i), Title: fmt.Sprintf("%03d", 300-i), PlayCount: 1})
	}
	got := mergeStatistics("x", []deviceStatistics{d})
	if len(got.Days) != 1100 || got.EarliestMonth != "2020-02" || got.TotalPlayCount != 4000 || len(got.TopSongs) != 10 || got.TopSongs[0].Title != "001" {
		t.Fatal(got.EarliestMonth, got.TopSongs)
	}
}
