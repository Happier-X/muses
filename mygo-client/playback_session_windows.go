package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func playbackSessionPath() string {
	return filepath.Join(appDataDirectory(), "playback-session.json")
}

func readPlaybackSessionFile() (playbackSession, bool, error) {
	data, err := os.ReadFile(playbackSessionPath())
	if errors.Is(err, os.ErrNotExist) {
		return playbackSession{}, false, nil
	}
	if err != nil {
		return playbackSession{}, false, err
	}
	var saved playbackSession
	if err := json.Unmarshal(data, &saved); err != nil {
		return playbackSession{}, false, err
	}
	return saved, true, nil
}

func writePlaybackSessionFile(saved playbackSession) error {
	path := playbackSessionPath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "playback-session-*.tmp")
	if err != nil {
		return err
	}
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if writeErr != nil || closeErr != nil {
		os.Remove(tmp.Name())
		if writeErr != nil {
			return writeErr
		}
		return closeErr
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

func sessionNeedsRemote(saved playbackSession) bool {
	if strings.HasPrefix(saved.SongID, "online:") {
		return true
	}
	for _, id := range saved.Original {
		if strings.HasPrefix(id, "online:") {
			return true
		}
	}
	for _, id := range saved.Queue {
		if strings.HasPrefix(id, "online:") {
			return true
		}
	}
	return false
}

func localSessionSnapshot(ctx context.Context, saved playbackSession) (playbackSession, song, bool) {
	originalSource := saved.Original
	if len(originalSource) == 0 {
		originalSource = saved.Queue
	}
	ids := make([]string, 0, len(originalSource)+len(saved.Queue)+1)
	seen := make(map[string]bool, len(originalSource)+len(saved.Queue)+1)
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, id := range originalSource {
		add(id)
	}
	for _, id := range saved.Queue {
		add(id)
	}
	add(saved.SongID)
	tracks, err := loadPlayableSongs(ctx, ids)
	if err != nil {
		return playbackSession{}, song{}, false
	}
	filter := func(source []string) []string {
		out := make([]string, 0, len(source))
		for _, id := range source {
			if _, ok := tracks[id]; ok {
				out = append(out, id)
			}
		}
		return out
	}
	original := filter(originalSource)
	queue := filter(saved.Queue)
	previous := saved.SongID
	songID := previous
	position := max(0, saved.PositionMs)
	if !slices.Contains(queue, songID) {
		songID = ""
		if len(queue) > 0 {
			songID = queue[0]
		}
	}
	if songID != previous || songID == "" {
		position = 0
	}
	repeat := saved.RepeatMode
	if repeat != "one" {
		repeat = "all"
	}
	return playbackSession{
		Original: original, Queue: queue, SongID: songID, PositionMs: position,
		ShuffleEnabled: saved.ShuffleEnabled, RepeatMode: repeat,
	}, tracks[songID], true
}

func (p *windowsPlayback) restoreSession(ctx context.Context) {
	if len(p.queue) > 0 {
		p.sessionRead = true
		return
	}
	request, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	saved, exists, err := readPlaybackSessionFile()
	if err != nil {
		exists = false
	}
	legacy := false
	if !exists {
		if err := call(request, "/player/session", nil, &saved); err != nil {
			return
		}
		legacy = true
	}
	var track song
	if sessionNeedsRemote(saved) {
		var remote playbackSession
		if err := call(request, "/player/session", nil, &remote); err != nil {
			return
		}
		saved = remote
		if saved.SongID != "" {
			track, _ = loadQueueTrack(request, saved.SongID)
		}
	} else {
		normalized, current, ok := localSessionSnapshot(request, saved)
		if !ok {
			return
		}
		saved, track = normalized, current
	}
	if legacy || exists {
		_ = writePlaybackSessionFile(saved)
	}
	p.sessionRead = true
	p.savedSession = saved
	p.lastSessionSave = time.Now()
	p.original, p.queue = slices.Clone(saved.Original), slices.Clone(saved.Queue)
	p.current.ShuffleEnabled, p.current.RepeatMode = saved.ShuffleEnabled, saved.RepeatMode
	if saved.SongID != "" {
		p.current.SongID = saved.SongID
		p.current.PositionMs = max(0, saved.PositionMs)
		if track.ID == saved.SongID {
			p.current.Song = &track
			p.current.DurationMs = track.DurationMs
			if track.DurationMs > 0 {
				p.current.PositionMs = min(p.current.PositionMs, track.DurationMs)
			}
		}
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
	if err := writePlaybackSessionFile(snapshot); err != nil {
		log.Printf("保存播放状态失败：%v", err)
		return
	}
	if sessionNeedsRemote(snapshot) {
		request, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		if err := call(request, "/player/session", snapshot, &struct{}{}); err != nil {
			log.Printf("保存在线播放状态失败：%v", err)
			return
		}
	}
	p.savedSession = snapshot
}
