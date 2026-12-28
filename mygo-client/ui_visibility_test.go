package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestRepeatWhileVisiblePausesWhenHidden(t *testing.T) {
	runs := 0
	tt := ui.NewTester(func() {
		repeatWhileVisible(ui.Current(), time.Second, func() {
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

func TestWindowHiddenFlag(t *testing.T) {
	var hidden *atomic.Bool
	tt := ui.NewTester(func() {
		hidden = windowHidden(ui.Current())
	}, 200, 100)
	defer checkAndCloseUI(t, tt)
	if hidden.Load() {
		t.Fatal("可见窗口不应标记为隐藏")
	}
	tt.SetWindowHidden(true)
	tt.Frame()
	if !hidden.Load() {
		t.Fatal("窗口隐藏后原子标志未更新")
	}
	tt.SetWindowHidden(false)
	tt.Frame()
	if hidden.Load() {
		t.Fatal("窗口显示后原子标志未恢复")
	}
}

func TestDownloadFeedPausesWhileHidden(t *testing.T) {
	var calls atomic.Int32
	var feed downloadFeed
	tt := ui.NewTester(func() {
		feed = newDownloadFeed(func() bool { return false }, func(context.Context) (downloadQueue, error) {
			calls.Add(1)
			return downloadQueue{Tasks: []downloadTask{{ID: "keep", Title: "任务"}}}, nil
		})
	}, 420, 600)
	defer checkAndCloseUI(t, tt)
	wait := func(done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			tt.Advance(time.Millisecond)
			if done() {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("下载队列读取未按预期完成", calls.Load())
	}
	wait(func() bool { return feed.model.Peek() != nil })
	if calls.Load() != 1 {
		t.Fatalf("初始读取次数异常: %d", calls.Load())
	}
	tt.SetWindowHidden(true)
	tt.Frame()
	tt.Advance(20 * time.Second)
	if calls.Load() != 1 {
		t.Fatalf("窗口隐藏后仍在读取下载队列: %d", calls.Load())
	}
	tt.SetWindowHidden(false)
	tt.Frame()
	tt.Advance(13 * time.Second)
	wait(func() bool { return calls.Load() == 2 })
}
