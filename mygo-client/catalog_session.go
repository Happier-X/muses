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

func catalogReference(s catalogSong, quality string) savedOnlineSong {
	uri := metasearch.TrackURI(s.Platform, s.MusicInfoJSON, "online", quality)
	display := s.displaySong()
	return savedOnlineSong{ID: display.ID, SourceID: "online", Path: uri, Title: s.Name, Artist: s.Artist, Album: s.Album, CoverURI: s.CoverURL, DurationMS: display.DurationMs}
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
	capacity := len(songs)
	for _, batch := range page.batches {
		capacity += len(batch)
	}
	seen := make(map[string]bool, capacity)
	for s := range page.tracks {
		seen[s.ID] = true
	}
	var tracks []savedOnlineSong
	for _, s := range songs {
		if group != "" && group != "preview" && s.Platform != group || s.Platform == "" || s.SongID == "" {
			return "", errors.New("歌曲平台或编号无效")
		}
		id := "online:" + s.Platform + ":" + s.SongID
		if !seen[id] {
			if tracks == nil {
				tracks = make([]savedOnlineSong, 0, len(songs))
			}
			tracks = append(tracks, catalogReference(s, quality))
			seen[id] = true
		}
	}
	if len(tracks) > 0 {
		if len(tracks)*2 < cap(tracks) {
			tracks = slices.Clone(tracks)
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
	wanted := map[string]savedOnlineSong{}
	for _, id := range ids {
		wanted[id] = savedOnlineSong{}
	}
	for i := len(c.pages) - 1; i >= 0 && len(seen) < len(wanted); i-- {
		for s := range c.pages[i].tracks {
			if _, ok := wanted[s.ID]; ok && !seen[s.ID] {
				wanted[s.ID] = s
				seen[s.ID] = true
				if len(seen) == len(wanted) {
					break
				}
			}
		}
	}
	for _, id := range ids {
		if s := wanted[id]; s.ID != "" {
			out = append(out, s)
			delete(wanted, id)
		}
	}
	return out
}
