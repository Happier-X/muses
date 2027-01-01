package main

import (
	"cmp"
	"math"
	"slices"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

type recentRecord struct {
	SongID, Title, Subtitle string
	HasCover                bool
	PlayedAt                int64
}

func recentEntries(records []recentRecord, now time.Time) []historyEntry {
	cutoff := now.Add(-183 * 24 * time.Hour).UnixMilli()
	// 复用读取时的临时切片，先排除过期记录，已按时间倒序时跳过排序。
	recent := slices.DeleteFunc(records, func(r recentRecord) bool { return r.PlayedAt < cutoff })
	newestFirst := func(a, b recentRecord) int { return cmp.Compare(b.PlayedAt, a.PlayedAt) }
	if !slices.IsSortedFunc(recent, newestFirst) {
		slices.SortStableFunc(recent, newestFirst)
	}
	seen := make(map[string]bool, len(recent))
	unique := slices.DeleteFunc(recent, func(r recentRecord) bool {
		if seen[r.SongID] {
			return true
		}
		seen[r.SongID] = true
		return false
	})
	entries := make([]historyEntry, 0, len(unique))
	for _, r := range unique {
		entries = append(entries, historyEntry{Song: song{ID: r.SongID, Title: r.Title, HasCover: r.HasCover}, Subtitle: r.Subtitle, PlayedAt: r.PlayedAt})
	}
	return entries
}

type deviceStatistics struct {
	TotalListenMS  int64
	TotalPlayCount int
	Days           map[string]dailyStatistics
	Songs          []rankedSong
}

func addDuration(a, b int64) int64 {
	if b <= 0 {
		return a
	}
	if math.MaxInt64-a < b {
		return math.MaxInt64
	}
	return a + b
}
func addPlays(a, b int) int { return int(min(int64(math.MaxInt32), int64(a)+int64(max(0, b)))) }

// UTF-16 中，两个补充平面字符的顺序与码点顺序相同。
// 只有一个字符需要代理对时，比较其高代理与另一个字符即可。
func compareStatisticsTitles(a, b string) int {
	for a != "" && b != "" {
		x, nx := utf8.DecodeRuneInString(a)
		y, ny := utf8.DecodeRuneInString(b)
		if x != y {
			if x > 0xffff && y <= 0xffff {
				x, _ = utf16.EncodeRune(x)
			} else if y > 0xffff && x <= 0xffff {
				y, _ = utf16.EncodeRune(y)
			}
			return cmp.Compare(x, y)
		}
		a, b = a[nx:], b[ny:]
	}
	return cmp.Compare(len(a), len(b))
}

// 本机在前，其他设备按同步快照顺序覆盖元数据。累计值独立于明细裁剪。
func mergeStatistics(revision string, devices []deviceStatistics) playStatistics {
	const dayLimit = 1100
	// 多个设备的日期可能重叠，按单个设备的最大天数预分配。
	capacity, songCapacity := 0, 0
	for _, d := range devices {
		capacity = max(capacity, len(d.Days))
		songCapacity = max(songCapacity, len(d.Songs))
	}
	result := playStatistics{Revision: revision, Days: make(map[string]dailyStatistics, min(capacity, dayLimit))}
	var earliest string
	positions := make(map[string]int, songCapacity)
	songs := make([]rankedSong, 0, songCapacity)
	for _, d := range devices {
		result.TotalListenMS = addDuration(result.TotalListenMS, d.TotalListenMS)
		result.TotalPlayCount = addPlays(result.TotalPlayCount, d.TotalPlayCount)
		for date, value := range d.Days {
			if len(result.Days) == 0 || date < earliest {
				earliest = date
			}
			old := result.Days[date]
			result.Days[date] = dailyStatistics{ListenMS: addDuration(old.ListenMS, value.ListenMS), PlayCount: addPlays(old.PlayCount, value.PlayCount)}
		}
		for _, track := range d.Songs {
			if i, ok := positions[track.SongID]; ok {
				track.PlayCount = addPlays(songs[i].PlayCount, track.PlayCount)
				songs[i] = track
			} else {
				positions[track.SongID] = len(songs)
				songs = append(songs, track)
			}
		}
	}
	if excess := len(result.Days) - dayLimit; excess == 1 {
		// 日历满后新增一天时，只需移除已知最早日期并找到下一天。
		delete(result.Days, earliest)
		first := true
		for date := range result.Days {
			if first || date < earliest {
				earliest, first = date, false
			}
		}
	} else if excess > 1 {
		dates := make([]string, 0, len(result.Days))
		for date := range result.Days {
			dates = append(dates, date)
		}
		slices.Sort(dates)
		for _, date := range dates[:excess] {
			delete(result.Days, date)
		}
		earliest = dates[excess]
	}
	if len(earliest) >= 7 {
		result.EarliestMonth = earliest[:7]
	}
	slices.SortStableFunc(songs, func(a, b rankedSong) int { return cmp.Compare(b.PlayCount, a.PlayCount) })
	songs = songs[:min(300, len(songs))]
	result.TopSongs = topStatisticsSongs(songs)
	return result
}

// 输入已按播放次数降序排列。只维护前十名，同次数按 UTF-16 标题排序，同名保留原顺序。
func topStatisticsSongs(songs []rankedSong) []rankedSong {
	if len(songs) == 0 {
		return nil
	}
	const limit = 10
	top := make([]rankedSong, 0, min(limit, len(songs)))
	for _, track := range songs {
		if len(top) == limit && track.PlayCount < top[limit-1].PlayCount {
			break
		}
		i := len(top)
		for i > 0 && top[i-1].PlayCount == track.PlayCount && compareStatisticsTitles(track.Title, top[i-1].Title) < 0 {
			i--
		}
		if i < limit {
			top = slices.Insert(top[:min(len(top), limit-1)], i, track)
		}
	}
	return top
}
