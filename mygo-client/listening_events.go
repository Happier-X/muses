package main

import (
	"context"
	"encoding/json"
	"errors"
	"muses/mygo-client/internal/preferences"
	"sync"
	"sync/atomic"
	"time"
)

// 事件以设备的单调时钟结算时长，日历归属按设备当时的本地日期。
type listeningEvent struct {
	Action             string
	Entry              *syncHistory
	IDs                []string
	ElapsedMS          int64
	OffsetMinutes      int
	Playing, Requested bool
}

type listeningSession struct {
	mu       sync.Mutex
	counting bool
	start    int64
}

var mediaListening listeningSession
var historyRevision atomic.Int64

func (s *listeningSession) settle(e listeningEvent) int64 {
	var ms int64
	if s.counting {
		ms = max(0, e.ElapsedMS-s.start)
	}
	switch e.Action {
	case "transition", "state":
		s.counting = e.Playing
	case "flush":
		s.counting = false
	}
	s.start = e.ElapsedMS
	return ms
}

func storedHistoryEntry(row syncHistory) listeningEntry {
	item := listeningEntry{SongID: row.SongID, Title: row.Title, Subtitle: row.Subtitle, CoverURI: strValue(row.CoverURI), PlayedAt: row.PlayedAt}
	if track := row.OnlineTrack; track != nil {
		item.OnlineTrack = &historyTrack{SourceID: track.SourceID, Path: track.Path, Artist: strValue(track.Artist), Album: strValue(track.Album), DurationMS: track.DurationMs}
	}
	return item
}

func (s *listeningSession) apply(ctx context.Context, e listeningEvent, now time.Time) error {
	if e.Action == "remove" {
		return removeListeningHistory(ctx, e.IDs)
	}
	switch e.Action {
	case "state", "transition", "checkpoint", "flush":
	default:
		return errors.New("未知播放事件")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ms := s.settle(e)
	if e.Action != "transition" || e.Entry == nil {
		return recordListening(ctx, nil, ms, now)
	}
	entry := storedHistoryEntry(*e.Entry)
	entry.PlayedAt = now.UnixMilli()
	return updateListening(ctx, func(data preferences.Snapshot) error {
		if err := changeHistory(data, now, &entry, nil); err != nil {
			return err
		}
		if e.Requested {
			return updateContribution(data, now, &entry, ms)
		}
		if ms > 0 {
			return updateContribution(data, now, nil, ms)
		}
		return nil
	})
}

func listeningRequest(ctx context.Context, data []byte) []byte {
	var e listeningEvent
	if json.Unmarshal(data, &e) != nil {
		return []byte("null")
	}
	if e.Action == "online" {
		rows, err := onlineHistory(ctx, e.IDs)
		if err != nil {
			return []byte("null")
		}
		result, _ := json.Marshal(rows)
		return result
	}
	now := time.Now().In(time.FixedZone("", e.OffsetMinutes*60))
	if err := mediaListening.apply(ctx, e, now); err != nil {
		return []byte("false")
	}
	return []byte("true")
}
