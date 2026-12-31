package main

import (
	"context"
	"sync"
	"time"
)

const (
	defaultArtworkEntries = 24
	maxPlaybackCovers     = 6
	defaultArtworkBytes   = 24 << 20
	defaultArtworkTTL     = 5 * time.Minute
)

// 封面缓存保存已解码的缩略图与取色结果。界面共享同一份位图，
// 超出条目或容量上限时淘汰最久未使用的封面。
type artworkCache struct {
	mu         sync.Mutex
	entries    map[string]artworkCacheEntry
	recent     []string
	inflight   map[string]*artworkCall
	maxEntries int
	maxBytes   int
	ttl        time.Duration
	now        func() time.Time
}

type artworkCacheEntry struct {
	artwork trackArtwork
	colored bool
	bytes   int
	expires time.Time
}

type artworkCall struct {
	id          string
	sampleColor bool
	done        chan struct{}
	cancel      context.CancelFunc
	waiters     int
	finished    bool
	artwork     trackArtwork
	err         error
}

var artworkMemoryCache = &artworkCache{ttl: defaultArtworkTTL}

// 释放缓存持有的位图。已发出的请求仍可交给原调用者，但不能再写回缓存。
func (c *artworkCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries, c.recent, c.inflight = nil, nil, nil
}

func (c *artworkCache) snapshot() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *artworkCache) limits() (entries, bytes int) {
	entries, bytes = c.maxEntries, c.maxBytes
	if entries <= 0 {
		entries = defaultArtworkEntries
	}
	if bytes <= 0 {
		bytes = defaultArtworkBytes
	}
	return entries, bytes
}

func artworkMemory(artwork trackArtwork) int {
	bytes := 64
	if artwork.bitmap != nil {
		width, height := artwork.bitmap.Size()
		bytes += width * height * 4
	}
	if artwork.flow != nil {
		bytes += len(artwork.flow.pixels) * 4
	}
	return bytes
}

func (c *artworkCache) touchLocked(id string) {
	for i, key := range c.recent {
		if key == id {
			c.recent = append(c.recent[:i], c.recent[i+1:]...)
			break
		}
	}
	c.recent = append(c.recent, id)
}

func (c *artworkCache) removeRecentLocked(id string) {
	for i, key := range c.recent {
		if key == id {
			c.recent = append(c.recent[:i], c.recent[i+1:]...)
			return
		}
	}
}

func (c *artworkCache) lookupLocked(id string, sampleColor bool) (trackArtwork, bool) {
	entry, ok := c.entries[id]
	if !ok {
		return trackArtwork{}, false
	}
	if !entry.expires.IsZero() && !c.snapshot().Before(entry.expires) {
		delete(c.entries, id)
		c.removeRecentLocked(id)
		return trackArtwork{}, false
	}
	if entry.artwork.bitmap == nil || sampleColor && !entry.colored {
		return trackArtwork{}, false
	}
	c.touchLocked(id)
	artwork := entry.artwork
	artwork.pending = false
	return artwork, true
}

func (c *artworkCache) lookup(id string, sampleColor bool) (trackArtwork, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lookupLocked(id, sampleColor)
}

func (c *artworkCache) trimLocked() {
	maxEntries, maxBytes := c.limits()
	now := c.snapshot()
	for id, entry := range c.entries {
		if !entry.expires.IsZero() && !now.Before(entry.expires) {
			delete(c.entries, id)
			c.removeRecentLocked(id)
		}
	}
	// 播放用的封面还持有流动背景。只保留最近几首，列表缩略图仍用原有额度。
	total, colored := 0, 0
	for i := len(c.recent) - 1; i >= 0; i-- {
		id := c.recent[i]
		entry := c.entries[id]
		if entry.colored {
			colored++
			if colored > maxPlaybackCovers {
				delete(c.entries, id)
				c.removeRecentLocked(id)
				continue
			}
		}
		total += entry.bytes
	}
	for len(c.entries) > maxEntries || total > maxBytes {
		if len(c.recent) == 0 {
			break
		}
		id := c.recent[0]
		c.recent = c.recent[1:]
		entry, ok := c.entries[id]
		if !ok {
			continue
		}
		delete(c.entries, id)
		total -= entry.bytes
	}
}

func (c *artworkCache) expiry() time.Time {
	if c.ttl <= 0 {
		return time.Time{}
	}
	return c.snapshot().Add(c.ttl)
}

func (c *artworkCache) rememberLocked(id string, artwork trackArtwork, colored bool) {
	if artwork.bitmap == nil {
		return
	}
	c.entries[id] = artworkCacheEntry{
		artwork: artwork, colored: colored, bytes: artworkMemory(artwork), expires: c.expiry(),
	}
	c.trimLocked()
}

func (c *artworkCache) remember(id string, artwork trackArtwork, colored bool) {
	artwork.id, artwork.pending = id, false
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]artworkCacheEntry{}
	}
	c.removeRecentLocked(id)
	c.touchLocked(id)
	c.rememberLocked(id, artwork, colored)
}

func (c *artworkCache) invalidate(id string) {
	if id == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, id)
	c.removeRecentLocked(id)
	if call := c.inflight[id]; call != nil {
		delete(c.inflight, id)
		if call.cancel != nil {
			call.cancel()
		}
	}
}

func (c *artworkCache) leave(call *artworkCall) {
	if call == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if call.finished || call.waiters == 0 {
		return
	}
	call.waiters--
	if call.waiters != 0 {
		return
	}
	if c.inflight[call.id] == call {
		delete(c.inflight, call.id)
	}
	if call.cancel != nil {
		call.cancel()
	}
}

func (c *artworkCache) join(ctx context.Context, id string, sampleColor bool,
	fetch func(context.Context, string, bool) (trackArtwork, error),
) (*artworkCall, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if artwork, ok := c.lookupLocked(id, sampleColor); ok {
		call := &artworkCall{id: id, sampleColor: sampleColor, done: make(chan struct{}), artwork: artwork}
		close(call.done)
		return call, nil
	}
	if call := c.inflight[id]; call != nil {
		call.waiters++
		return call, nil
	}
	if c.inflight == nil {
		c.inflight = map[string]*artworkCall{}
	}
	call := &artworkCall{id: id, sampleColor: sampleColor, done: make(chan struct{}), waiters: 1}
	loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
	call.cancel = cancel
	c.inflight[id] = call
	go c.run(loadCtx, call, fetch)
	return call, nil
}

func (c *artworkCache) run(ctx context.Context, call *artworkCall,
	fetch func(context.Context, string, bool) (trackArtwork, error),
) {
	artwork, err := fetch(ctx, call.id, call.sampleColor)
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if artwork.id == "" {
		artwork.id = call.id
	}
	artwork.pending = false
	c.mu.Lock()
	call.artwork, call.err = artwork, err
	call.finished = true
	if c.inflight[call.id] == call {
		delete(c.inflight, call.id)
		if err == nil && artwork.bitmap != nil {
			if c.entries == nil {
				c.entries = map[string]artworkCacheEntry{}
			}
			c.removeRecentLocked(call.id)
			c.touchLocked(call.id)
			c.rememberLocked(call.id, artwork, call.sampleColor)
		}
	}
	close(call.done)
	call.cancel()
	c.mu.Unlock()
}

func (c *artworkCache) load(ctx context.Context, id string, sampleColor bool,
	fetch func(context.Context, string, bool) (trackArtwork, error),
) (trackArtwork, error) {
	if id == "" {
		return trackArtwork{}, nil
	}
	for {
		if artwork, ok := c.lookup(id, sampleColor); ok {
			return artwork, nil
		}
		call, err := c.join(ctx, id, sampleColor, fetch)
		if err != nil {
			return trackArtwork{id: id}, err
		}
		select {
		case <-call.done:
			if call.artwork.bitmap == nil {
				return trackArtwork{id: id}, call.err
			}
			if !sampleColor || call.sampleColor {
				return call.artwork, call.err
			}
		case <-ctx.Done():
			c.leave(call)
			return trackArtwork{id: id}, ctx.Err()
		}
	}
}
