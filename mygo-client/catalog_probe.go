package main

import (
	"context"
	"sync"
	"time"

	workflow "muses/mygo-client/internal/metadata"
)

type probeKey struct {
	url      string
	expected int64
}

type mediaProbe struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	ok      bool
}

type probeGroup struct {
	mu     sync.Mutex
	active map[probeKey]*mediaProbe
}

var audioProbes probeGroup

// 只合并正在进行的请求，不缓存成功或失败。不同曲长需要分别判断试听片段。
func (g *probeGroup) check(ctx context.Context, url string, expected int64) []byte {
	if ctx.Err() != nil {
		return nil
	}
	key := probeKey{url, expected}
	g.mu.Lock()
	p := g.active[key]
	if p == nil {
		if g.active == nil {
			g.active = make(map[probeKey]*mediaProbe)
		}
		probeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), workflow.AudioProbeTimeoutMS*time.Millisecond)
		p = &mediaProbe{done: make(chan struct{}), cancel: cancel}
		g.active[key] = p
		go func() {
			defer cancel()
			p.ok = len(catalogMedia(probeCtx, url, false, expected)) != 0
			g.mu.Lock()
			if g.active[key] == p {
				delete(g.active, key)
			}
			close(p.done)
			g.mu.Unlock()
		}()
	}
	p.waiters++
	g.mu.Unlock()
	select {
	case <-p.done:
		if ctx.Err() == nil && p.ok {
			return []byte{1}
		}
	case <-ctx.Done():
		g.mu.Lock()
		p.waiters--
		if p.waiters == 0 && g.active[key] == p {
			delete(g.active, key)
			p.cancel()
		}
		g.mu.Unlock()
	}
	return nil
}
