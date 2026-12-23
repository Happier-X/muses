package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"muses/mygo-client/internal/preferences"
)

// 只持久化可重新解析的引用，不能把带时效的直链或歌词写进播放快照。
type savedOnlineSong struct {
	ID         string `json:"id"`
	SourceID   string `json:"sourceId"`
	Path       string `json:"path"`
	Title      string `json:"title"`
	Artist     string `json:"artist,omitempty"`
	Album      string `json:"album,omitempty"`
	DurationMS int64  `json:"durationMs,omitempty"`
	CoverURI   string `json:"coverUri,omitempty"`
}

func (s savedOnlineSong) track() song {
	return song{ID: s.ID, Title: s.Title, Artist: s.Artist, Album: s.Album, DurationMs: s.DurationMS, HasCover: strings.TrimSpace(s.CoverURI) != ""}
}

func onlineQueueIDs(queue []string) []string {
	var ids []string
	seen := make(map[string]bool)
	for _, id := range queue {
		if strings.HasPrefix(id, "online:") && !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	return ids
}

func queueReferences(ids []string, groups ...[]savedOnlineSong) []savedOnlineSong {
	found := make(map[string]savedOnlineSong)
	for _, group := range groups {
		for _, v := range group {
			if _, ok := found[v.ID]; !ok && validTrackReference(v.Path) {
				found[v.ID] = v
			}
		}
	}
	result := make([]savedOnlineSong, 0, len(ids))
	for _, id := range ids {
		if v, ok := found[id]; ok {
			result = append(result, v)
		}
	}
	return result
}

// 旧版 Go 文件只记录编号。优先取旧队列保存的引用，再用半年内的播放历史补齐。
func (s *playbackSession) importOnline() error {
	ids := onlineQueueIDs(s.Queue)
	if len(ids) == 0 {
		return nil
	}
	if len(s.OnlineSongs) > 0 && len(queueReferences(ids, s.OnlineSongs)) == len(ids) {
		s.OnlineSongs = queueReferences(ids, s.OnlineSongs)
		return nil
	}
	p, err := preferences.Load(filepath.Join(appDataDirectory(), "muses_settings.preferences_pb"), "playback_snapshot", "recent_plays")
	if err != nil {
		return err
	}
	var snapshot struct{ OnlineSongs []savedOnlineSong }
	if raw := p.String("playback_snapshot"); raw != "" {
		if err = json.Unmarshal([]byte(raw), &snapshot); err != nil {
			return err
		}
	}
	var history struct{ Entries []json.RawMessage }
	var recent []savedOnlineSong
	if json.Unmarshal([]byte(p.String("recent_plays")), &history) == nil {
		cutoff := time.Now().Add(-183 * 24 * time.Hour).UnixMilli()
		for _, raw := range history.Entries {
			var row struct {
				SongID, Title, CoverURI string
				PlayedAt                json.Number
				OnlineTrack             *savedOnlineSong
			}
			if json.Unmarshal(raw, &row) != nil || row.OnlineTrack == nil {
				continue
			}
			if ms, e := row.PlayedAt.Int64(); e != nil || ms < cutoff {
				continue
			}
			v := *row.OnlineTrack
			v.ID, v.Title, v.CoverURI = row.SongID, row.Title, row.CoverURI
			recent = append(recent, v)
		}
	}
	s.OnlineSongs = queueReferences(ids, s.OnlineSongs, snapshot.OnlineSongs, recent)
	return nil
}

func (s *playbackSession) captureOnline(ctx context.Context, last playbackSession) error {
	ids := onlineQueueIDs(s.Queue)
	if len(ids) == 0 {
		return nil
	}
	if s.SongID == last.SongID && slices.Equal(s.Queue, last.Queue) && len(last.OnlineSongs) == len(ids) {
		s.OnlineSongs = last.OnlineSongs
		return nil
	}
	s.OnlineSongs = queueReferences(ids, last.OnlineSongs)

	request, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var response struct{ Songs []savedOnlineSong }
	if err := call(request, "/player/online-tracks", map[string][]string{"songIds": ids}, &response); err != nil {
		if len(s.OnlineSongs) == len(ids) {
			return nil
		}
		return err
	}
	s.OnlineSongs = queueReferences(ids, response.Songs, last.OnlineSongs)
	if len(s.OnlineSongs) < len(ids) {
		return s.importOnline()
	}
	return nil
}

// 恢复队列时只更新内存。首次访问引擎时再登记，避免仅展示暂停状态就启动 JVM。
type pendingTracks struct {
	mu    sync.Mutex
	songs []savedOnlineSong
}

var restoredTracks pendingTracks

func (p *pendingTracks) set(songs []savedOnlineSong) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.songs = songs
}
func (p *pendingTracks) register(ctx context.Context, e endpoint) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.songs) == 0 {
		return nil
	}
	if err := e.request(ctx, local, "/player/online-tracks", map[string]any{"restore": p.songs}, &struct{}{}); err != nil {
		return err
	}
	p.songs = nil
	return nil
}
