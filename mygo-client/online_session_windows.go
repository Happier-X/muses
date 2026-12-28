package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"muses/mygo-client/internal/preferences"
)

// 旧版 Go 文件只记录编号。优先取旧队列保存的引用，再用半年内的播放历史补齐。
func (s *playbackSession) importOnline() error {
	ids := onlineQueueIDs(s.Queue)
	if len(ids) == 0 {
		return nil
	}
	refs := newQueueReferenceSet(ids)
	refs.collect(s.OnlineSongs)
	if refs.missing == 0 {
		s.OnlineSongs = refs.ordered(ids)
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
	refs.collect(snapshot.OnlineSongs)
	var history struct{ Entries []json.RawMessage }
	if refs.missing > 0 && json.Unmarshal([]byte(p.String("recent_plays")), &history) == nil {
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
			v := row.OnlineTrack
			v.ID, v.Title, v.CoverURI = row.SongID, row.Title, row.CoverURI
			refs.add(v)
			if refs.missing == 0 {
				break
			}
		}
	}
	s.OnlineSongs = refs.ordered(ids)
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

// 只读取未登记的恢复队列。请求引擎时不持有这把锁。
func (p *pendingTracks) lookup(ids []string) []savedOnlineSong {
	p.mu.Lock()
	songs := p.songs
	p.mu.Unlock()
	if len(songs) == 0 {
		return nil
	}
	return queueReferences(ids, songs)
}

// 队列和封面只查询已运行的引擎。即使握手文件过期也不触发重启。
func displayOnlineTracks(ctx context.Context, ids []string) ([]savedOnlineSong, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pending := restoredTracks.lookup(ids)
	if len(pending) == len(ids) {
		return pending, nil
	}
	e, err := readEndpoint()
	if err != nil {
		return desktopReferences(ctx, ids, nil)
	}
	var response struct{ Songs []savedOnlineSong }
	probe, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := e.request(probe, local, "/player/online-tracks", map[string][]string{"songIds": ids}, &response); err != nil {
		return pending, err
	}
	return queueReferences(ids, pending, response.Songs), ctx.Err()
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
