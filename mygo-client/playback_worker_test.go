package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestQueueSnapshot(t *testing.T) {
	var cached queueSnapshot
	first := state{QueueRevision: 1, Queue: []string{"甲", "乙", "甲"}}
	cached.accept(&first)
	progress := state{QueueRevision: 1, Queue: []string{}, PositionMs: 1234}
	cached.accept(&progress)
	if !slices.Equal(progress.Queue, first.Queue) || &progress.Queue[0] != &first.Queue[0] || progress.PositionMs != 1234 {
		t.Fatal("进度轮询没有复用同一版本的队列")
	}
	reordered := state{QueueRevision: 2, Queue: []string{"甲", "甲", "乙"}}
	cached.accept(&reordered)
	if !slices.Equal(cached.ids, []string{"甲", "甲", "乙"}) || first.Queue[1] != "乙" {
		t.Fatal("重排结果错误或改写了旧队列")
	}
	cached.accept(&state{QueueRevision: 3, Queue: []string{}})
	if len(cached.ids) != 0 {
		t.Fatal("清空队列后仍在使用旧版本")
	}
	cached.accept(&state{Queue: []string{"丙"}})
	cached.accept(&state{})
	if len(cached.ids) != 0 {
		t.Fatal("无版本信息时应使用完整结果")
	}
}

func TestPlaybackCommandQueueRevision(t *testing.T) {
	var cached queueSnapshot
	if cached.requestBody(nil) != nil {
		t.Fatal("首次连接必须读取完整队列")
	}
	cached.accept(&state{QueueRevision: 42, Queue: []string{"甲", "乙"}})
	seek := map[string]any{"positionMs": int64(123), "songId": "乙"}
	for _, body := range []any{nil, control("next").body, control("previous").body, seek,
		map[string]string{"mode": "one"}, map[string]bool{"enabled": true}} {
		raw, err := json.Marshal(cached.requestBody(body))
		var args map[string]any
		if err != nil || json.Unmarshal(raw, &args) != nil || args["queueRevision"] != float64(42) {
			t.Fatal(string(raw), err)
		}
		delete(args, "queueRevision")
		if body != nil {
			want, _ := json.Marshal(body)
			got, _ := json.Marshal(args)
			if string(got) != string(want) {
				t.Fatalf("命令参数变化 %s，预期 %s", got, want)
			}
		}
	}
	if len(seek) != 2 {
		t.Fatal("改写了界面持有的命令")
	}
}

func BenchmarkQueuePoll(b *testing.B) {
	ids := make([]string, 10000)
	for i := range ids {
		ids[i] = fmt.Sprintf("local-%032d", i)
	}
	for _, mode := range []string{"full", "unchanged"} {
		b.Run(mode, func(b *testing.B) {
			payload := map[string]any{"songId": ids[0], "positionMs": 1234, "queue": ids}
			if mode == "unchanged" {
				payload["queue"], payload["queueRevision"] = []string{}, 1
			}
			data, err := json.Marshal(payload)
			if err != nil {
				b.Fatal(err)
			}
			cached := queueSnapshot{revision: 1, ids: ids}
			for b.Loop() {
				var next state
				if err := json.Unmarshal(data, &next); err != nil {
					b.Fatal(err)
				}
				cached.accept(&next)
				if len(next.Queue) != len(ids) {
					b.Fatal("队列丢失")
				}
			}
			b.ReportMetric(float64(len(data)), "wire-B/op")
		})
	}
}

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

func TestLibraryReadyBeforeSettings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		v := screen{songs: ui.NewSignal[*library](nil), libraryError: ui.NewSignal(""), preferences: ui.NewSignalFunc(playbackSettings{}, nil)}
		posts := make(chan func(), 2)
		resume := make(chan struct{})
		go v.runLibraryWithSettings(ctx, func(f func()) { posts <- f },
			func(context.Context, *library) error { return nil },
			func(_ context.Context, p *playbackSettings) error { <-resume; p.Quality = "old"; return nil })
		synctest.Wait()
		if len(posts) != 1 {
			close(resume)
			t.Fatal("偏好读取阻塞了曲库显示")
		}
		(<-posts)()
		v.preferences.Set(playbackSettings{Quality: "new"})
		close(resume)
		(<-posts)()
		if v.songs.Peek() == nil || v.preferences.Peek().Quality != "new" {
			t.Fatal("曲库未发布或启动时覆盖了新设置")
		}
	})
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
