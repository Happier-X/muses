package main

import (
	"bytes"
	"hash/crc32"
	"image"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

func backdropTestCover() *flowCover {
	cover := &flowCover{width: 32, height: 24, pixels: make([]uint32, 32*24)}
	for i := range cover.pixels {
		cover.pixels[i] = flowPack(255, uint32(i*11), uint32(i*7), uint32(i*3))
	}
	return cover
}

func BenchmarkBackdropFrame(b *testing.B) {
	cover := backdropTestCover()
	var renderer flowRenderer
	var shown, spare *image.RGBA
	b.ReportAllocs()
	for b.Loop() {
		spare, shown = shown, renderer.render(cover, 1920, 1080, 1.5, spare)
	}
}

func TestBackdropFrameChannelAverage(t *testing.T) {
	for radius := 0; radius <= flowMaxRadius; radius++ {
		avg := flowChannelAverage(radius)
		window := 2*radius + 1
		for sum := 0; sum <= 255*window; sum++ {
			if got, want := avg(sum), uint32(sum/window); got != want {
				t.Fatalf("半径 %d，通道和 %d，均值为 %d，预期 %d", radius, sum, got, want)
			}
		}
	}
}

func TestBackdropFrameRefreshesSamples(t *testing.T) {
	cover := backdropTestCover()
	var renderer flowRenderer
	first := renderer.render(cover, 1080, 1920, 0, nil)
	next := renderer.render(cover, 1080, 1920, 3, nil)
	if bytes.Equal(first.Pix, next.Pix) {
		t.Fatal("尺寸不变时流光应随时间变化")
	}
	for i := range cover.pixels {
		cover.pixels[i] = 0xff503020
	}
	solid := renderer.render(cover, 1080, 1920, 3, first)
	if solid != first {
		t.Fatal("同尺寸帧未复用已替换的缓冲区")
	}
	if !bytes.Equal(solid.Pix, bytes.Repeat([]byte{0x50, 0x30, 0x20, 0xff}, len(solid.Pix)/4)) {
		t.Fatal("换图后仍残留上一帧的采样颜色")
	}
}

func TestBackdropFramePixels(t *testing.T) {
	cover := backdropTestCover()
	var renderer flowRenderer
	first := renderer.render(cover, 1920, 1080, 1.5, nil)
	saved := bytes.Clone(first.Pix)
	var frame *image.RGBA
	// 原渲染器在固定相位下的像素校验值，覆盖缩小、扩容和恢复尺寸。
	for _, tc := range []struct {
		width, height int
		want          uint32
	}{
		{1920, 1080, 1886942610}, {320, 640, 2460348095}, {1, 1, 2099048879},
		{2560, 3840, 1367037907}, {1920, 1080, 1886942610},
	} {
		frame = renderer.render(cover, tc.width, tc.height, 2.5, frame)
		if got := crc32.ChecksumIEEE(frame.Pix); got != tc.want {
			t.Fatalf("%d×%d 背景像素发生变化，校验值 %d", tc.width, tc.height, got)
		}
		if !bytes.Equal(first.Pix, saved) {
			t.Fatal("后续渲染覆盖了已提交的帧")
		}
	}
}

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
		var buffers []*image.RGBA
		var frames int
		tt := ui.NewTester(func() {
			ui.Show(open, func() {
				watchBackdropFrames(viewport, cover.Get, func(source *flowCover, frame *image.RGBA) {
					displayed = source
					if frame != nil {
						frames++
						buffers = append(buffers, frame)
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
		for range 2 {
			startFrame()
			tt.Frame()
		}
		if frames != 3 || buffers[0] == buffers[1] || buffers[0] != buffers[2] {
			t.Fatal("应交替使用两个缓冲区，不能改写仍在显示的帧")
		}
		cover.Set(first)
		timers(1)
		startFrame()
		tt.Frame()
		if frames != 4 || buffers[3] == buffers[2] || buffers[2].Pix[0] == 0 {
			t.Fatal("切歌时改写了正在淡出的背景")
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
		if frames != 4 {
			t.Fatal("离开播放页后仍在交付流光帧")
		}
	})
}
