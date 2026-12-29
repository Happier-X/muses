package main

import (
	"image"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestBackdropFrameReleasesOutgoingBitmap(t *testing.T) {
	var out outgoingBackdrop
	var view *ui.Context
	tt := ui.NewTester(func() {
		view = ui.Current()
		out = newOutgoingBackdrop(ui.Animation{Duration: 500 * time.Millisecond, NonMotion: true})
	}, 320, 160)
	defer checkAndCloseUI(t, tt)
	first := ui.NewBitmap(image.NewNRGBA(image.Rect(0, 0, 4, 4)))
	second := ui.NewBitmap(image.NewNRGBA(image.Rect(0, 0, 4, 4)))
	out.replace(first)
	tt.Advance(300 * time.Millisecond)
	if out.bitmap.Peek() != first || out.fade.Peek() <= 0 || out.fade.Peek() >= 1 {
		t.Fatal("淡化过程中应保留旧背景")
	}
	out.replace(second)
	tt.Advance(250 * time.Millisecond)
	if out.bitmap.Peek() != second {
		t.Fatal("连续切歌时上一轮淡化提前清除了新背景")
	}
	tt.Advance(300 * time.Millisecond)
	if out.bitmap.Peek() != nil {
		t.Fatal("淡化完成后仍持有旧位图")
	}
	out.replace(first)
	out.replace(nil)
	if out.bitmap.Peek() != nil || out.fade.Peek() != 0 {
		t.Fatal("清空封面应立即停止淡化")
	}
	view.DisableAnimations()
	out.replace(second)
	if out.bitmap.Peek() != nil {
		t.Fatal("禁用动画后不应保留旧背景")
	}
}

func TestBackdropFrameLifecycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		size := ui.Size{Width: 320, Height: 160}
		viewport := ui.NewSignal(size)
		cover := ui.NewSignal[*flowCover](nil)
		open := ui.NewSignal(true)
		var displayed *flowCover
		var frames int
		tt := ui.NewTester(func() {
			ui.Show(open, func() {
				watchBackdropFrames(viewport, cover.Get, func(source *flowCover, frame *image.NRGBA) {
					displayed = source
					if frame != nil {
						frames++
					}
				})
			})
		}, 320, 160)
		defer checkAndCloseUI(t, tt)
		timers := func(want int) {
			t.Helper()
			if got := tt.Timers(); got != want {
				t.Fatalf("流光计时器数量为 %d，预期 %d", got, want)
			}
		}
		startFrame := func() {
			t.Helper()
			delay, ok := tt.NextTimer()
			if !ok || delay < 16*time.Millisecond || delay > 50*time.Millisecond {
				t.Fatalf("流光帧计时异常 %v", delay)
			}
			// Advance 最后还会运行 16 毫秒的一帧，让结果停在 Post 队列中。
			tt.Advance(delay - 16*time.Millisecond)
			synctest.Wait()
		}
		timers(0)
		first := &flowCover{width: 1, height: 1, pixels: []uint32{0xff00ff00}}
		second := &flowCover{width: 1, height: 1, pixels: []uint32{0xffff0000}}
		cover.Set(first)
		timers(1)
		viewport.Set(ui.Size{Height: 160})
		timers(0)
		viewport.Set(size)
		timers(1)
		tt.SetWindowHidden(true)
		timers(0)
		tt.Advance(time.Minute)
		tt.SetWindowHidden(false)
		timers(1)
		startFrame()
		cover.Set(second)
		tt.Frame()
		if frames != 0 {
			t.Fatal("更换封面后仍交付了旧帧")
		}
		timers(1)
		startFrame()
		tt.Frame()
		if frames != 1 || displayed != second {
			t.Fatal("未显示新封面的流光帧")
		}
		cover.Set(nil)
		timers(0)
		if displayed != nil {
			t.Fatal("移除封面后应清除流光帧")
		}
		cover.Set(first)
		startFrame()
		open.Set(false)
		timers(0)
		tt.Frame()
		if frames != 1 {
			t.Fatal("离开播放页后仍在交付流光帧")
		}
	})
}
