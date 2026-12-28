package main

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestLibraryLoadDoesNotBlockPlayback(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	v := screen{
		requests: make(chan command, 1), reload: make(chan struct{}, 1),
		player: ui.NewSignalFunc(state{}, nil), busy: ui.NewSignal(true),
		commandError: ui.NewSignal(""), playerError: ui.NewSignal(""),
		nativeOpening: ui.NewSignal(false), trackCommandPending: ui.NewSignal(false),
		libraryError: ui.NewSignal(""),
	}
	reading, stopped, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	callbacks := make(chan func(), 8)
	post := func(fn func()) { callbacks <- fn }
	go func() {
		defer close(stopped)
		v.runLibrary(ctx, post, func(req context.Context, _ *library) error {
			close(reading)
			<-req.Done()
			return req.Err()
		})
	}()
	<-reading
	go func() {
		defer close(finished)
		v.runPlayback(ctx, post, func(_ context.Context, cmd command, out *state) error {
			if cmd.path == "/player/next" {
				out.SongID = "next"
			}
			return nil
		})
	}()
	apply := func() {
		t.Helper()
		select {
		case fn := <-callbacks:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatal("曲库读取阻塞播放控制")
		}
	}
	apply()
	if v.busy.Peek() {
		t.Fatal("初始状态未解除忙碌")
	}
	v.send(control("next"))
	apply()
	if v.player.Peek().SongID != "next" || v.busy.Peek() {
		t.Fatal("未及时响应切歌")
	}
	cancel()
	<-stopped
	<-finished
	for len(callbacks) > 0 {
		apply()
	}
	if v.libraryError.Peek() != "" {
		t.Fatal("退出后仍写入曲库错误")
	}
}
