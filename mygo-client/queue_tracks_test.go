package main

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestQueueTrackCachePartialFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var cached *ui.Signal[map[string]song]
		var reads atomic.Int32
		ids := ui.NewSignalFunc([]string{"本地", "online:a"}, nil)
		tt := ui.NewTester(func() {
			cached = queueTrackCache(ids.Get,
				func() map[string]*song { return nil },
				func(ctx context.Context, ids []string) (map[string]song, error) {
					if reads.Add(1) == 1 {
						return map[string]song{"本地": {ID: "本地", Title: "本地曲目"}}, errors.New("在线会话暂不可用")
					}
					if !slices.Equal(ids, []string{"online:a"}) {
						t.Errorf("重试重复读取已命中曲目 %v", ids)
					}
					return map[string]song{"online:a": {ID: "online:a"}}, nil
				})
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		if cached.Peek()["本地"].Title != "本地曲目" {
			t.Fatal("在线查询失败时丢失了已查到的本地歌曲")
		}
		tt.Advance(2 * time.Second)
		flushUI(tt)
		if reads.Load() != 2 || len(cached.Peek()) != 2 || cached.Peek()["online:a"].ID != "online:a" {
			t.Fatal("恢复后没有合并两批结果", cached.Peek())
		}
	})
}

func TestQueueTrackCacheRetryMissingOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ids := ui.NewSignalFunc([]string{"甲", "乙"}, nil)
		var cached *ui.Signal[map[string]song]
		var reads atomic.Int32
		load := func(ctx context.Context, missing []string) (map[string]song, error) {
			n := reads.Add(1)
			if n == 1 {
				return map[string]song{"甲": {ID: "甲"}}, nil
			}
			if !slices.Equal(missing, []string{"乙"}) {
				t.Errorf("不应重复查询已命中歌曲 %v", missing)
			}
			if n == 2 {
				return nil, errors.New("暂时不可用")
			}
			return map[string]song{"乙": {ID: "乙", HasCover: true}}, nil
		}
		tt := ui.NewTester(func() {
			cached = queueTrackCache(ids.Get, func() map[string]*song { return nil }, load)
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		check := func(wait time.Duration, want int32) {
			t.Helper()
			tt.Advance(wait)
			flushUI(tt)
			if reads.Load() != want || cached.Peek()["甲"].ID != "甲" {
				t.Fatalf("查询 %d 次，缓存 %v", reads.Load(), cached.Peek())
			}
		}
		check(time.Second, 1)
		ids.Set([]string{"乙", "甲", "乙"})
		tt.Frame()
		check(time.Second, 2)
		check(5*time.Second, 2)
		check(time.Second, 3)
		if !cached.Peek()["乙"].HasCover {
			t.Fatal("重试未恢复封面信息")
		}
		check(time.Minute, 3)
	})
}

func TestQueueTrackCacheRetryLifecycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ids := ui.NewSignalFunc([]string{"甲"}, nil)
		open := ui.NewSignal(true)
		var reads atomic.Int32
		tt := ui.NewTester(func() {
			ui.Show(open.Get, func() {
				queueTrackCache(ids.Get, func() map[string]*song { return nil }, func(context.Context, []string) (map[string]song, error) {
					reads.Add(1)
					return nil, errors.New("引用失效")
				})
			})
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		check := func(wait time.Duration, want int32) {
			t.Helper()
			tt.Frame()
			flushUI(tt)
			tt.Advance(wait)
			flushUI(tt)
			if reads.Load() != want {
				t.Fatalf("应查询 %d 次，实际 %d 次", want, reads.Load())
			}
		}
		check(2*time.Second, 2)
		check(6*time.Second, 3)
		check(time.Minute, 3)
		ids.Set([]string{"乙"})
		check(time.Second, 4)
		tt.SetWindowHidden(true)
		check(time.Minute, 4)
		tt.SetWindowHidden(false)
		check(time.Second, 5)
		open.Set(false)
		check(time.Minute, 5)
	})
}

func TestQueueTrackCacheIncremental(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ids := ui.NewSignalFunc([]string{"本地", "甲", "甲"}, nil)
		known := ui.NewSignalFunc(map[string]*song{"本地": {ID: "本地"}}, nil)
		var cached *ui.Signal[map[string]song]
		calls := make(chan []string, 10)
		load := func(ctx context.Context, missing []string) (map[string]song, error) {
			calls <- missing
			if slices.Contains(missing, "失败") {
				return nil, errors.New("暂时不可用")
			}
			found := map[string]song{}
			for _, id := range missing {
				found[id] = song{ID: id}
			}
			return found, nil
		}
		tt := ui.NewTester(func() { cached = queueTrackCache(ids.Get, known.Get, load) }, 420, 640)
		defer checkAndCloseUI(t, tt)
		check := func(want string, retained ...string) {
			t.Helper()
			tt.Frame()
			flushUI(tt)
			select {
			case got := <-calls:
				if want == "" || !slices.Equal(got, []string{want}) {
					t.Fatalf("应补查 %q，实际 %v", want, got)
				}
			default:
				if want != "" {
					t.Fatalf("未补查 %s", want)
				}
			}
			if len(cached.Peek()) != len(retained) {
				t.Fatal("缓存范围错误", cached.Peek())
			}
			for _, id := range retained {
				if cached.Peek()[id].ID != id {
					t.Fatal("缺少缓存", id)
				}
			}
		}
		check("甲", "甲")
		ids.Set([]string{"甲", "本地"})
		check("", "甲")
		ids.Set([]string{"乙", "甲", "乙"})
		check("乙", "甲", "乙")
		ids.Set([]string{"失败", "乙"})
		check("失败", "乙")
		ids.Set([]string{"乙", "甲"})
		check("甲", "甲", "乙")
		known.Set(map[string]*song{"乙": {ID: "乙"}})
		check("", "甲")
		ids.Set(nil)
		check("")
	})
}

func TestQueueTrackCachePending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ids := ui.NewSignalFunc([]string{"甲", "乙"}, nil)
		visible := ui.NewSignal(true)
		var reads, cancelled atomic.Int32
		var cached *ui.Signal[map[string]song]
		tt := ui.NewTester(func() {
			ui.Show(visible.Get, func() {
				cached = queueTrackCache(ids.Get, func() map[string]*song { return nil }, func(ctx context.Context, missing []string) (map[string]song, error) {
					reads.Add(1)
					<-ctx.Done()
					cancelled.Add(1)
					return map[string]song{"甲": {ID: "甲"}}, nil
				})
			})
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		ids.Set([]string{"乙", "甲", "甲"})
		tt.Frame()
		flushUI(tt)
		if reads.Load() != 1 || cancelled.Load() != 0 {
			t.Fatal("重排中断了正在进行的查询")
		}
		ids.Set([]string{"丙"})
		tt.Frame()
		flushUI(tt)
		visible.Set(false)
		tt.Frame()
		flushUI(tt)
		if reads.Load() != 2 || cancelled.Load() != 2 || len(cached.Peek()) != 0 {
			t.Fatal("未取消旧请求或迟到结果污染了缓存")
		}
	})
}
