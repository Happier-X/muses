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
		flushUI(tt)
		if calls.Load() != 2 {
			t.Fatal("窗口恢复后应立即读取一次队列", calls.Load())
		}
		tt.Advance(12 * time.Second)
		flushUI(tt)
		if calls.Load() != 3 {
			t.Fatal("恢复后应按空闲间隔轮询一次", calls.Load())
		}
	})
}

func TestDownloadFeedStartsHidden(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mounted *ui.Signal[bool]
		var calls atomic.Int32
		tt := ui.NewTester(func() {
			mounted = ui.NewSignal(false)
			ui.DynamicOn(mounted.Get, func(show bool) {
				if show {
					newDownloadFeed(func() bool { return false }, func(context.Context) (downloadQueue, error) {
						calls.Add(1)
						return downloadQueue{}, nil
					})
				}
			})
		}, 420, 600)
		defer checkAndCloseUI(t, tt)
		tt.SetWindowHidden(true)
		mounted.Set(true)
		tt.Frame()
		flushUI(tt)
		if calls.Load() != 0 {
			t.Fatal("隐藏时进入下载页不应读取队列")
		}
		tt.SetWindowHidden(false)
		tt.Frame()
		flushUI(tt)
		if calls.Load() != 1 {
			t.Fatal("首次显示下载页应读取一次队列", calls.Load())
		}
	})
}

func TestDownloadFeedDropsHiddenRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		var feed downloadFeed
		var pending context.Context
		release := make(chan struct{})
		tt := ui.NewTester(func() {
			feed = newDownloadFeed(func() bool { return false }, func(ctx context.Context) (downloadQueue, error) {
				switch calls.Add(1) {
				case 2:
					pending = ctx
					<-release
					return downloadQueue{}, context.Canceled
				default:
					return downloadQueue{}, nil
				}
			})
		}, 420, 600)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		first := feed.model.Peek()
		feed.refresh()
		flushUI(tt)
		tt.SetWindowHidden(true)
		tt.Frame()
		flushUI(tt)
		if pending == nil || pending.Err() != context.Canceled || feed.refreshing.Peek() {
			t.Error("隐藏后应立即取消在途读取并结束刷新")
		}
		feed.refresh()
		flushUI(tt)
		if first == nil || feed.model.Peek() != first || calls.Load() != 2 || feed.refreshing.Peek() {
			t.Error("隐藏时应保留原队列并忽略刷新")
		}
		tt.SetWindowHidden(false)
		tt.Frame()
		flushUI(tt)
		current := feed.model.Peek()
		close(release)
		flushUI(tt)
		if current == nil || current == first || feed.model.Peek() != current || feed.loadError.Peek() != "" || calls.Load() != 3 {
			t.Fatal("旧请求干扰了恢复后的下载队列", calls.Load(), feed.loadError.Peek())
		}
	})
}
