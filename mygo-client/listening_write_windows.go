package main

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"muses/mygo-client/internal/preferences"
)

func (v orderedValues[T]) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, item := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		key, _ := json.Marshal(item.key)
		raw, err := json.Marshal(item.value)
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(raw)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

type historyTrack struct {
	SourceID   string `json:"sourceId"`
	Path       string `json:"path"`
	Artist     string `json:"artist,omitempty"`
	Album      string `json:"album,omitempty"`
	DurationMS int64  `json:"durationMs"`
}
type listeningEntry struct {
	SongID      string        `json:"songId"`
	Title       string        `json:"title"`
	Subtitle    string        `json:"subtitle"`
	CoverURI    string        `json:"coverUri,omitempty"`
	PlayedAt    int64         `json:"playedAt,string"`
	OnlineTrack *historyTrack `json:"onlineTrack,omitempty"`
}

func historyEntryFor(ctx context.Context, id string) (listeningEntry, error) {
	var row songRow
	var found bool
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		var err error
		row, found, err = loadSongRow(ctx, tx, id)
		return err
	})
	if err != nil {
		return listeningEntry{}, err
	}
	var track song
	var entry listeningEntry
	if found && !row.Missing {
		track = songFromRow(row)
		entry.CoverURI = nullText(row.CoverURI)
		if row.SourceType == "ONLINE" && validTrackReference(row.Path) {
			entry.OnlineTrack = &historyTrack{row.SourceID, row.Path, track.Artist, track.Album, track.DurationMs}
		}
	} else if strings.HasPrefix(id, "online:") {
		s := playbackSession{Queue: []string{id}, SongID: id}
		if err = s.captureOnline(ctx, playbackSession{}); err != nil {
			return entry, err
		}
		if len(s.OnlineSongs) == 0 {
			return entry, errors.New("在线曲目引用已失效")
		}
		online := s.OnlineSongs[0]
		track = online.track()
		entry.CoverURI = online.CoverURI
		entry.OnlineTrack = &historyTrack{online.SourceID, online.Path, online.Artist, online.Album, online.DurationMS}
	} else {
		return entry, errors.New("曲目不存在")
	}
	entry.SongID, entry.Title = track.ID, track.Title
	var parts []string
	for _, part := range []string{track.Artist, track.Album} {
		if strings.TrimSpace(part) != "" {
			parts = append(parts, part)
		}
	}
	entry.Subtitle = strings.Join(parts, " - ")
	return entry, nil
}

// 保留未修改历史条目的原始字段，旧版的在线引用及未知字段不随裁剪丢失。
func changeHistory(data preferences.Snapshot, now time.Time, entry *listeningEntry, remove map[string]bool) error {
	var history struct {
		Version string            `json:"version"`
		Entries []json.RawMessage `json:"entries"`
	}
	if raw := data.String("recent_plays"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &history); err != nil {
			return err
		}
	}
	history.Version = "1"
	rows := make([]json.RawMessage, 0, len(history.Entries)+1)
	if entry != nil {
		raw, err := json.Marshal(entry)
		if err != nil {
			return err
		}
		rows = append(rows, raw)
	}
	cutoff := now.Add(-183 * 24 * time.Hour).UnixMilli()
	for _, raw := range history.Entries {
		var row struct {
			SongID   string
			PlayedAt json.Number
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return err
		}
		played, err := row.PlayedAt.Int64()
		if err != nil {
			return err
		}
		if played >= cutoff && !remove[row.SongID] && (entry == nil || entry.SongID != row.SongID) {
			rows = append(rows, raw)
		}
	}
	history.Entries = rows
	encoded, err := json.Marshal(history)
	if err == nil {
		data["recent_plays"] = string(encoded)
	}
	return err
}

func updateContribution(data preferences.Snapshot, now time.Time, entry *listeningEntry, ms int64) error {
	var stats storedStats
	if raw := data.String("play_stats"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &stats); err != nil {
			return err
		}
	}
	stats.Version = "1"
	if stats.Days == nil {
		stats.Days = map[string]storedDay{}
	}
	date := now.Format("2006-01-02")
	day := stats.Days[date]
	if ms > 0 {
		day.ListenMS = statNumber(addDuration(int64(day.ListenMS), ms))
		stats.TotalListenMS = statNumber(addDuration(int64(stats.TotalListenMS), ms))
	}
	if entry != nil {
		day.PlayCount = statNumber(addPlays(day.PlayCount.count(), 1))
		stats.TotalPlayCount = statNumber(addPlays(stats.TotalPlayCount.count(), 1))
		idx := slices.IndexFunc(stats.Songs, func(item orderedEntry[storedSong]) bool { return item.key == entry.SongID })
		if idx < 0 {
			idx = len(stats.Songs)
			stats.Songs = append(stats.Songs, orderedEntry[storedSong]{key: entry.SongID})
		}
		song := &stats.Songs[idx].value
		song.Title, song.Subtitle, song.CoverURI = &entry.Title, entry.Subtitle, entry.CoverURI
		song.PlayCount = statNumber(addPlays(song.PlayCount.count(), 1))
		if len(stats.Songs) > 300 {
			slices.SortStableFunc(stats.Songs, func(a, b orderedEntry[storedSong]) int { return cmp.Compare(b.value.PlayCount, a.value.PlayCount) })
			stats.Songs = stats.Songs[:300]
		}
	}
	stats.Days[date] = day
	if len(stats.Days) > 1100 {
		for _, old := range slices.Sorted(maps.Keys(stats.Days))[:len(stats.Days)-1100] {
			delete(stats.Days, old)
		}
	}
	raw, err := json.Marshal(stats)
	if err == nil {
		data["play_stats"] = string(raw)
	}
	return err
}

func recordListening(ctx context.Context, entry *listeningEntry, ms int64, now time.Time) error {
	if entry == nil && ms <= 0 {
		return nil
	}
	return updateListening(ctx, func(data preferences.Snapshot) error {
		if entry != nil {
			row := *entry
			row.PlayedAt = now.UnixMilli()
			if err := changeHistory(data, now, &row, nil); err != nil {
				return err
			}
		}
		return updateContribution(data, now, entry, ms)
	})
}

func removeListeningHistory(ctx context.Context, ids []string) error {
	remove := make(map[string]bool, len(ids))
	for _, id := range ids {
		remove[id] = true
	}
	return updateListening(ctx, func(data preferences.Snapshot) error { return changeHistory(data, time.Now(), nil, remove) })
}
