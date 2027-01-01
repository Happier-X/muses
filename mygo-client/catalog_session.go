package main

import (
	"context"
	"crypto/rand"
	"errors"
	metasearch "muses/mygo-client/internal/metadata"
	"slices"
	"strings"
	"sync"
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

// 每次翻页只追加本页的新曲目，历史批次只读，分支翻页也不改写旧队列。
type catalogPage struct {
	id, group string
	batches   [][]savedOnlineSong
}

func (p catalogPage) tracks(yield func(savedOnlineSong) bool) {
	for _, batch := range p.batches {
		for _, track := range batch {
			if !yield(track) {
				return
			}
		}
	}
}

type catalogSession struct {
	mu    sync.RWMutex
	pages []catalogPage
}

var currentCatalog catalogSession

func catalogReference(s catalogSong, id, quality string) savedOnlineSong {
	uri := metasearch.TrackURI(s.Platform, s.MusicInfoJSON, "online", quality)
	ref := savedOnlineSong{ID: id, SourceID: "online", Path: uri, Title: s.Name, Artist: s.Artist, Album: s.Album, CoverURI: s.CoverURL}
	if s.DurationMS != nil {
		ref.DurationMS = *s.DurationMS
	}
	return ref
}

func registerCatalog(ctx context.Context, group, parent string, songs []catalogSong) (string, error) {
	var prefs playbackSettings
	if err := readPlaybackSettings(ctx, &prefs); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return currentCatalog.register(group, parent, prefs.Quality, songs)
}

func (c *catalogSession) register(group, parent, quality string, songs []catalogSong) (string, error) {
	page := catalogPage{group: group}
	if parent != "" {
		c.mu.RLock()
		i := slices.IndexFunc(c.pages, func(p catalogPage) bool { return p.id == parent && group != "" && p.group == group })
		if i >= 0 {
			page.batches = slices.Clip(c.pages[i].batches)
		}
		c.mu.RUnlock()
		if i < 0 {
			return "", errors.New("搜索结果已失效，请重新搜索")
		}
	}
	// 只索引本页的新编号，历史批次越长也无需扩大去重表。
	pending := make(map[string]bool, len(songs))
	ids := make([]string, len(songs))
	for i := range songs {
		s := &songs[i]
		if group != "" && group != "preview" && s.Platform != group || s.Platform == "" || s.SongID == "" {
			return "", errors.New("歌曲平台或编号无效")
		}
		id := "online:" + s.Platform + ":" + s.SongID
		if !pending[id] {
			pending[id] = true
			ids[i] = id
		}
	}
	for _, batch := range page.batches {
		for i := range batch {
			delete(pending, batch[i].ID)
		}
	}
	if len(pending) > 0 {
		tracks := make([]savedOnlineSong, 0, len(pending))
		for i, id := range ids {
			if pending[id] {
				tracks = append(tracks, catalogReference(songs[i], id, quality))
			}
		}
		page.batches = append(page.batches, tracks)
	}
	page.id = rand.Text()
	c.mu.Lock()
	defer c.mu.Unlock()
	count, oldest := 0, -1
	for i, p := range c.pages {
		if p.group == group {
			count++
			if oldest < 0 {
				oldest = i
			}
		}
	}
	if count >= 12 {
		c.pages = slices.Delete(c.pages, oldest, oldest+1)
	}
	c.pages = append(c.pages, page)
	return page.id, nil
}

func (c *catalogSession) selectTracks(pages, ids []string) []savedOnlineSong {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := []savedOnlineSong{}
	seen := map[string]bool{}
	if len(pages) > 0 {
		for _, id := range pages {
			for _, p := range c.pages {
				if p.id != id {
					continue
				}
				if len(pages) == 1 && len(p.batches) > 0 {
					return slices.Concat(p.batches...)
				}
				for s := range p.tracks {
					if !seen[s.ID] {
						out = append(out, s)
						seen[s.ID] = true
					}
				}
				break
			}
		}
		return out
	}
	wanted := make(map[string]*savedOnlineSong, len(ids))
	for _, id := range ids {
		wanted[id] = nil
	}
	// 分支页面共享不可变批次，按页面从新到旧只查一次。
	visited := make(map[*savedOnlineSong]bool)
	remaining := len(wanted)
search:
	for i := len(c.pages) - 1; i >= 0 && remaining > 0; i-- {
		for _, batch := range c.pages[i].batches {
			if len(batch) == 0 || visited[&batch[0]] {
				continue
			}
			visited[&batch[0]] = true
			for j := range batch {
				s := &batch[j]
				if prev, ok := wanted[s.ID]; ok && prev == nil {
					wanted[s.ID] = s
					remaining--
					if remaining == 0 {
						break search
					}
				}
			}
		}
	}
	for _, id := range ids {
		if s := wanted[id]; s != nil {
			out = append(out, *s)
			delete(wanted, id)
		}
	}
	return out
}
