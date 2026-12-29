package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestListeningFeedVisibilityAndRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var reads, cancelled atomic.Int32
		var applied []int
		var refresh func()
		read := func(ctx context.Context, after string) (string, int, error) {
			n := int(reads.Add(1))
			if after == "" {
				return "a", n, nil
			}
			if n == 2 {
				return after, 0, nil
			}
			<-ctx.Done()
			cancelled.Add(1)
			return "late", 99, nil
		}
		tt := ui.NewTester(func() {
			_, _, refresh = listeningFeed(time.Second, read, func(value int) { applied = append(applied, value) })
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		flushUI(tt)
		flushUI(tt)
		if reads.Load() != 3 || len(applied) != 1 {
			t.Fatalf("相同版本不应重复渲染，读取 %d，应用 %v", reads.Load(), applied)
		}
		tt.SetWindowHidden(true)
		flushUI(tt)
		tt.Advance(time.Minute)
		flushUI(tt)
		if reads.Load() != 3 || cancelled.Load() != 1 || len(applied) != 1 {
			t.Fatal("隐藏后旧订阅仍在运行或改写了内容")
		}
		tt.SetWindowHidden(false)
		flushUI(tt)
		flushUI(tt)
		if len(applied) != 2 || applied[1] != 4 {
			t.Fatalf("恢复后未读取完整快照 %v", applied)
		}
		refresh()
		refresh()
		tt.Frame()
		flushUI(tt)
		flushUI(tt)
		if len(applied) != 3 || applied[2] != 6 || reads.Load() != 7 {
			t.Fatalf("手动刷新未合并或有旧数据覆盖 %v，读取 %d", applied, reads.Load())
		}
	})
}

func TestListeningFeedRetryWhileVisible(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var reads atomic.Int32
		var status *ui.Signal[string]
		tt := ui.NewTester(func() {
			_, status, _ = listeningFeed(time.Second, func(ctx context.Context, after string) (string, int, error) {
				reads.Add(1)
				if after == "" {
					return "a", 1, nil
				}
				return "", 0, errors.New("暂时不可用")
			}, func(int) {})
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		flushUI(tt)
		if status.Peek() == "" {
			t.Fatal("未展示错误")
		}
		tt.Advance(3 * time.Second)
		flushUI(tt)
		if reads.Load() != 3 {
			t.Fatalf("未按时重试，读取 %d 次", reads.Load())
		}
		tt.SetWindowHidden(true)
		tt.Advance(6 * time.Second)
		flushUI(tt)
		if reads.Load() != 3 {
			t.Fatal("隐藏后仍在重试")
		}
	})
}
