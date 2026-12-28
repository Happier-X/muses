package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// 在等待者进入 select 时同步测试，不依赖并发请求的网络时序。
type probeWaitContext struct {
	context.Context
	ready chan struct{}
	once  sync.Once
}

func (c *probeWaitContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.ready) })
	return c.Context.Done()
}

func TestProbeSharedRequest(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		select {
		case <-release:
			w.Header().Set("Content-Type", "audio/mpeg")
			w.Write([]byte{1})
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	var g probeGroup
	start := func(ctx context.Context, expected int64) <-chan []byte {
		c := &probeWaitContext{Context: ctx, ready: make(chan struct{})}
		reply := make(chan []byte, 1)
		go func() { reply <- g.check(c, server.URL, expected) }()
		select {
		case <-c.ready:
		case <-time.After(3 * time.Second):
			t.Fatal("探测未启动")
		}
		return reply
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := start(ctx, 60000)
	second := start(t.Context(), 60000)
	other := start(t.Context(), 180000)
	cancel()
	if b := <-first; len(b) != 0 {
		t.Fatal("已取消的调用仍收到结果")
	}
	close(release)
	if len(<-second) != 1 || len(<-other) != 1 || calls.Load() != 2 {
		t.Fatal("探测合并或时长隔离失败", calls.Load())
	}
	if len(g.check(t.Context(), server.URL, 60000)) != 1 || calls.Load() != 3 {
		t.Fatal("已完成的探测不应复用")
	}
}

func TestProbeCancelLastWaiter(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(stopped)
	}))
	defer server.Close()
	var g probeGroup
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan []byte, 1)
	go func() { result <- g.check(ctx, server.URL, 0) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("探测未到达测试服务器")
	}
	cancel()
	if len(<-result) != 0 {
		t.Fatal("取消后仍接受地址")
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("最后一个等待者取消后请求未中止")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.active) != 0 {
		t.Fatal("残留探测任务")
	}
}
