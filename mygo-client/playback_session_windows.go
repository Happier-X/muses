package main

import (
	"context"
	"log"
	"slices"
	"time"
)

type playbackSession struct {
	Original       []string `json:"original"`
	Queue          []string `json:"queue"`
	SongID         string   `json:"songId"`
	PositionMs     int64    `json:"positionMs"`
	ShuffleEnabled bool     `json:"shuffleEnabled"`
	RepeatMode     string   `json:"repeatMode"`
}

func (p *windowsPlayback) restoreSession(ctx context.Context) {
	if len(p.queue) > 0 {
		p.sessionRead = true
		return
	}
	request, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var saved playbackSession
	if err := call(request, "/player/session", nil, &saved); err != nil {
		return
	}
	p.sessionRead = true
	p.savedSession = saved
	p.lastSessionSave = time.Now()
	p.original, p.queue = slices.Clone(saved.Original), slices.Clone(saved.Queue)
	p.current.ShuffleEnabled, p.current.RepeatMode = saved.ShuffleEnabled, saved.RepeatMode
	if saved.SongID != "" {
		p.load(ctx, saved.SongID, true)
		position := max(0, saved.PositionMs)
		if p.current.DurationMs > 0 {
			position = min(position, p.current.DurationMs)
		}
		if p.native != nil && position > 0 {
			p.seekNative(time.Duration(position) * time.Millisecond)
		}
		p.current.PositionMs = position
	}
}

func (p *windowsPlayback) saveSession(ctx context.Context) {
	if !p.sessionRead || ctx.Err() != nil {
		return
	}
	last := p.savedSession
	songID, position := p.current.SongID, p.current.PositionMs
	if !slices.Contains(p.queue, songID) {
		songID, position = "", 0
	}
	if songID == last.SongID && position == last.PositionMs &&
		p.current.ShuffleEnabled == last.ShuffleEnabled && p.current.RepeatMode == last.RepeatMode &&
		slices.Equal(p.original, last.Original) && slices.Equal(p.queue, last.Queue) {
		return
	}
	p.lastSessionSave = time.Now()
	snapshot := playbackSession{
		Original: append([]string{}, p.original...), Queue: append([]string{}, p.queue...),
		SongID: songID, PositionMs: position,
		ShuffleEnabled: p.current.ShuffleEnabled, RepeatMode: p.current.RepeatMode,
	}
	request, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := call(request, "/player/session", snapshot, &struct{}{}); err != nil {
		log.Printf("保存播放状态失败：%v", err)
		return
	}
	p.savedSession = snapshot
}
