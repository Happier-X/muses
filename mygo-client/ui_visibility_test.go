package main

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestRepeatWhileVisiblePausesWhenHidden(t *testing.T) {
	runs := 0
	tt := ui.NewTester(func() {
		repeatWhileVisible(time.Second, func() {
			runs++
		})
	}, 320, 200)
	defer checkAndCloseUI(t, tt)
	tt.Advance(900 * time.Millisecond)
	if runs != 0 {
		t.Fatalf("计时未到不应执行，实际 %d 次", runs)
	}
	tt.Advance(150 * time.Millisecond)
	if runs != 1 {
		t.Fatalf("可见时每秒应执行一次，实际 %d 次", runs)
	}
	tt.SetWindowHidden(true)
	tt.Frame()
	tt.Advance(5 * time.Second)
	if runs != 1 {
		t.Fatalf("窗口隐藏后不应继续轮询，实际 %d 次", runs)
	}
	tt.SetWindowHidden(false)
	tt.Frame()
	tt.Advance(1001 * time.Millisecond)
	if runs != 2 {
		t.Fatalf("窗口显示后应恢复轮询，实际 %d 次", runs)
	}
}

func TestDownloadFeedPausesWhileHidden(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		var feed downloadFeed
		tt := ui.NewTester(func() {
			feed = newDownloadFeed(func() bool { return false }, func(context.Context) (downloadQueue, error) {
				calls.Add(1)
				return downloadQueue{Tasks: []downloadTask{{ID: "keep", Title: "任务"}}}, nil
			})
		}, 420, 600)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		if feed.model.Peek() == nil {
			t.Fatal("下载队列更新异常", calls.Load(), feed.loadError.Peek())
		}
		if calls.Load() != 1 {
			t.Fatalf("初始读取次数异常: %d", calls.Load())
		}
		tt.SetWindowHidden(true)
		tt.Frame()
		tt.Advance(20 * time.Second)
		flushUI(tt)
		if calls.Load() != 1 {
			t.Fatalf("窗口隐藏后仍在读取下载队列: %d", calls.Load())
		}
		tt.SetWindowHidden(false)
		tt.Frame()
		tt.Advance(13 * time.Second)
		flushUI(tt)
		if calls.Load() != 2 {
			t.Fatal("下载队列更新异常", calls.Load(), feed.loadError.Peek())
		}
	})
}
