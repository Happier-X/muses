package main

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"
	"unicode/utf16"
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

func TestHistoryListStableLatest(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	at := now.UnixMilli()
	records := []recentRecord{
		{SongID: "a", PlayedAt: at - 1},
		{SongID: "b", PlayedAt: at},
		{SongID: "a", PlayedAt: at, Title: "首次", Subtitle: "甲", HasCover: true},
		{SongID: "a", PlayedAt: at, Title: "重复"},
		{SongID: "c", PlayedAt: at - 2},
	}
	got := recentEntries(records, now)
	if len(got) != 3 || got[0].Song.ID != "b" || got[1].Song.ID != "a" || got[2].Song.ID != "c" ||
		got[1].Song.Title != "首次" || got[1].Subtitle != "甲" || !got[1].Song.HasCover {
		t.Fatal(got)
	}
}

func BenchmarkRecentEntries(b *testing.B) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	for _, mixed := range []bool{false, true} {
		b.Run(fmt.Sprintf("mixed=%t", mixed), func(b *testing.B) {
			src := make([]recentRecord, 2000)
			for i := range src {
				id, hours := i, i
				if mixed {
					id, hours = i%500, (i*137)%8000
				}
				src[i] = recentRecord{SongID: fmt.Sprint(id), PlayedAt: now.Add(-time.Duration(hours) * time.Hour).UnixMilli()}
			}
			work := make([]recentRecord, len(src))
			b.ReportAllocs()
			for b.Loop() {
				copy(work, src)
				recentEntries(work, now)
			}
		})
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

func BenchmarkStatisticsTiedTitles(b *testing.B) {
	devices := []deviceStatistics{{Songs: make([]rankedSong, 300)}}
	for i := range devices[0].Songs {
		devices[0].Songs[i] = rankedSong{SongID: fmt.Sprint(i), Title: fmt.Sprintf("同名专辑 🎵 曲目 %03d", i*137%300), PlayCount: 1}
	}
	b.ReportAllocs()
	for b.Loop() {
		if len(mergeStatistics("r", devices).TopSongs) != 10 {
			b.Fatal("排行数量错误")
		}
	}
}

func TestStatisticsTiedTitleOrder(t *testing.T) {
	titles := []string{"曲\ue000", "曲🎶", "曲🎵", "曲", "曲\uffff", "曲🎵", "曲\ud7ff", "曲𠀀", "曲\xff", ""}
	var songs []rankedSong
	for i, title := range titles {
		songs = append(songs, rankedSong{SongID: fmt.Sprint(i), Title: title, PlayCount: 3})
	}
	got := mergeStatistics("r", []deviceStatistics{{Songs: songs}}).TopSongs
	slices.SortStableFunc(songs, func(a, b rankedSong) int {
		return slices.Compare(utf16.Encode([]rune(a.Title)), utf16.Encode([]rune(b.Title)))
	})
	if !slices.Equal(got, songs) {
		t.Fatalf("同次数排行应保留 UTF-16 顺序和相同标题的原始顺序，得到 %v，预期 %v", got, songs)
	}
}

func TestStatisticsTopTenTies(t *testing.T) {
	for _, n := range []int{0, 1, 9, 10, 11, 42, 300, 301, 600} {
		var songs []rankedSong
		for i := range n {
			songs = append(songs, rankedSong{SongID: fmt.Sprint(i), Title: fmt.Sprint((i * 7) % 5), PlayCount: (i*17)%3 + 1})
		}
		got := mergeStatistics("r", []deviceStatistics{{Songs: songs}}).TopSongs
		// 用原有的两次稳定排序核对并列边界和 300 首候选上限。
		slices.SortStableFunc(songs, func(a, b rankedSong) int { return b.PlayCount - a.PlayCount })
		want := songs[:min(300, n)]
		slices.SortStableFunc(want, func(a, b rankedSong) int {
			if a.PlayCount != b.PlayCount {
				return b.PlayCount - a.PlayCount
			}
			return compareStatisticsTitles(a.Title, b.Title)
		})
		if !slices.Equal(got, want[:min(10, n)]) {
			t.Fatalf("%d 首歌曲的前十名不一致，得到 %v，预期 %v", n, got, want[:min(10, n)])
		}
	}
}

func BenchmarkStatisticsCalendar(b *testing.B) {
	first := time.Date(2020, 1, 31, 0, 0, 0, 0, time.UTC)
	for _, count := range []int{365, 1100, 1101} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			d := deviceStatistics{Days: make(map[string]dailyStatistics)}
			for i := range count {
				d.Days[first.AddDate(0, 0, i).Format(time.DateOnly)] = dailyStatistics{PlayCount: 1}
			}
			b.ReportAllocs()
			for b.Loop() {
				mergeStatistics("r", []deviceStatistics{d})
			}
		})
	}
}

func TestStatisticsCalendarRetention(t *testing.T) {
	first := time.Date(2020, 1, 31, 0, 0, 0, 0, time.UTC)
	a := deviceStatistics{Days: make(map[string]dailyStatistics)}
	for i := range 1100 {
		a.Days[first.AddDate(0, 0, i).Format(time.DateOnly)] = dailyStatistics{PlayCount: 1}
	}
	b := deviceStatistics{Days: map[string]dailyStatistics{"2020-02-01": {PlayCount: 2}}}
	got := mergeStatistics("r", []deviceStatistics{b, a})
	if len(got.Days) != 1100 || got.EarliestMonth != "2020-01" || got.Days["2020-02-01"].PlayCount != 3 {
		t.Fatal("合并重叠日期后不应提前裁剪", got.EarliestMonth, len(got.Days))
	}
	b.Days["2025-01-01"] = dailyStatistics{PlayCount: 1}
	got = mergeStatistics("r", []deviceStatistics{a, b})
	if _, ok := got.Days["2020-01-31"]; ok || len(got.Days) != 1100 || got.EarliestMonth != "2020-02" || got.Days["2020-02-01"].PlayCount != 3 {
		t.Fatal("跨设备超限后应仅移除最早一天", got.EarliestMonth, len(got.Days))
	}
	// 跨设备补入多天，裁剪边界跨过闰年二月。
	for i := range 30 {
		b.Days[first.AddDate(0, 0, 1100+i).Format(time.DateOnly)] = dailyStatistics{PlayCount: 1}
	}
	got = mergeStatistics("r", []deviceStatistics{b, a})
	if len(got.Days) != 1100 || got.EarliestMonth != "2020-03" || got.Days["2020-03-02"].PlayCount != 1 || got.Days["2025-01-01"].PlayCount != 1 {
		t.Fatal("一次补入多天后应保留最新的 1100 天", got.EarliestMonth, len(got.Days))
	}
	if _, ok := got.Days["2020-03-01"]; ok {
		t.Fatal("裁剪后仍保留了边界之前的日期")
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
