package main

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestQueueAddedOnlyAfterConfirmation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		v := screen{
			requests: make(chan command, 1), player: ui.NewSignalFunc(state{}, nil),
			busy: ui.NewSignal(true), commandError: ui.NewSignal(""), playerError: ui.NewSignal(""),
			nativeOpening: ui.NewSignal(false), trackCommandPending: ui.NewSignal(false),
		}
		callbacks := make(chan func())
		go v.runPlayback(ctx, func(fn func()) { callbacks <- fn }, func(_ context.Context, cmd command, out *state) error {
			if cmd.queueTrack == nil {
				return nil
			}
			switch cmd.queueTrack.ID {
			case "失败":
				return errors.New("入队失败")
			case "未入队":
				return nil
			default:
				out.Queue = []string{cmd.queueTrack.ID}
			}
			return nil
		})
		(<-callbacks)()
		for _, id := range []string{"失败", "未入队", "已入队"} {
			v.send(addToQueue(song{ID: id, Title: "曲名"}))
			(<-callbacks)()
			if id != "已入队" && len(v.queueAdded) > 0 {
				t.Fatal("缓存了未确认的曲目", v.queueAdded)
			}
		}
		if v.queueAdded["已入队"].Title != "曲名" {
			t.Fatal("未缓存已确认的曲目")
		}
	})
}

func TestQueueAddedPrune(t *testing.T) {
	v := screen{player: ui.NewSignalFunc(state{Queue: []string{"甲", "乙", "甲"}}, nil),
		queueAdded: map[string]song{"甲": {ID: "甲"}, "乙": {ID: "乙"}}}
	queue := []string{"甲", "丙"}
	v.syncQueueAdded(queue, &song{ID: "丙"})
	if len(v.queueAdded) != 2 || v.queueAdded["甲"].ID != "甲" || v.queueAdded["丙"].ID != "丙" {
		t.Fatal("未保留重复队列中仍存在的歌曲", v.queueAdded)
	}
	v.player.Set(state{Queue: queue})
	v.syncQueueAdded(nil, nil)
	if len(v.queueAdded) != 0 {
		t.Fatal("清空队列后仍保留曲目缓存")
	}
}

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
