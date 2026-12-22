package main

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"time"
	"unicode/utf16"
)

type recentRecord struct {
	SongID, Title, Subtitle string
	HasCover                bool
	PlayedAt                int64
}

func recentEntries(records []recentRecord, now time.Time) []historyEntry {
	cutoff := now.Add(-183 * 24 * time.Hour).UnixMilli()
	slices.SortStableFunc(records, func(a, b recentRecord) int { return cmp.Compare(b.PlayedAt, a.PlayedAt) })
	entries := make([]historyEntry, 0, len(records))
	seen := make(map[string]bool, len(records))
	for _, r := range records {
		if r.PlayedAt < cutoff || seen[r.SongID] {
			continue
		}
		seen[r.SongID] = true
		entries = append(entries, historyEntry{Song: song{ID: r.SongID, Title: r.Title, HasCover: r.HasCover}, Subtitle: r.Subtitle, PlayedAt: r.PlayedAt})
	}
	return entries
}

func loadRecent(ctx context.Context, body any, after string) (string, []historyEntry, error) {
	var data struct {
		Revision string
		Entries  []recentRecord
	}
	if err := call(ctx, "/library/history-data", body, &data); err != nil {
		return "", nil, err
	}
	if data.Revision == "" || (data.Revision != after && data.Entries == nil) {
		return "", nil, errors.New("历史记录快照不完整")
	}
	return data.Revision, recentEntries(data.Entries, time.Now()), nil
}

type deviceStatistics struct {
	TotalListenMS  int64
	TotalPlayCount int
	Days           map[string]dailyStatistics
	Songs          []rankedSong
}

func loadStatistics(ctx context.Context, body any, after string) (playStatistics, error) {
	var data struct {
		Revision string
		Devices  []deviceStatistics
	}
	if err := call(ctx, "/library/statistics-data", body, &data); err != nil {
		return playStatistics{}, err
	}
	if data.Revision == "" || (data.Revision != after && len(data.Devices) == 0) {
		return playStatistics{}, errors.New("播放统计快照不完整")
	}
	return mergeStatistics(data.Revision, data.Devices), nil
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

// 本机在前，其他设备按同步快照顺序覆盖元数据。累计值独立于明细裁剪。
func mergeStatistics(revision string, devices []deviceStatistics) playStatistics {
	result := playStatistics{Revision: revision, Days: make(map[string]dailyStatistics)}
	positions := map[string]int{}
	var songs []rankedSong
	for _, d := range devices {
		result.TotalListenMS = addDuration(result.TotalListenMS, d.TotalListenMS)
		result.TotalPlayCount = addPlays(result.TotalPlayCount, d.TotalPlayCount)
		for date, value := range d.Days {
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
	dates := make([]string, 0, len(result.Days))
	for date := range result.Days {
		dates = append(dates, date)
	}
	slices.Sort(dates)
	if len(dates) > 1100 {
		for _, date := range dates[:len(dates)-1100] {
			delete(result.Days, date)
		}
		dates = dates[len(dates)-1100:]
	}
	if len(dates) > 0 && len(dates[0]) >= 7 {
		result.EarliestMonth = dates[0][:7]
	}
	slices.SortStableFunc(songs, func(a, b rankedSong) int { return cmp.Compare(b.PlayCount, a.PlayCount) })
	songs = songs[:min(300, len(songs))]
	// 同次数沿用 JVM 的 UTF-16 标题顺序，完全相同时保留首次出现顺序。
	slices.SortStableFunc(songs, func(a, b rankedSong) int {
		if a.PlayCount != b.PlayCount {
			return cmp.Compare(b.PlayCount, a.PlayCount)
		}
		return slices.Compare(utf16.Encode([]rune(a.Title)), utf16.Encode([]rune(b.Title)))
	})
	result.TopSongs = slices.Clone(songs[:min(10, len(songs))])
	return result
}
