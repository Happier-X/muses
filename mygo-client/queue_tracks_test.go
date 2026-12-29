package main

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
)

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
