package main

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// playerBackdrop 对齐原版播放页的动态流光背景：从封面取样四乘四色场，
// 每 50 毫秒生成一帧低分辨率色场，切换封面时用 500 毫秒交叉淡化。
func playerBackdrop(artwork func() trackArtwork, opacity func() float32) {
	layer := ui.Box().Style(
		s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill),
		s.Background(s.Hex("#05070d")), s.Overflow(s.Clip), ui.LiveOpacity(opacity),
	)
	current := ui.NewSignal[*ui.Bitmap](nil)
	previous := ui.NewSignal[*ui.Bitmap](nil)
	fadeAnimation := ui.Animation{
		Duration: 500 * time.Millisecond, Ease: ui.CubicBezier(0, 0, .58, 1), NonMotion: true,
	}
	fade := ui.NewAnimated(1, fadeAnimation)
	previousFade := ui.NewAnimated(0, fadeAnimation)

	var cover atomic.Pointer[flowCover]
	var generation atomic.Uint64
	var frameWidth, frameHeight atomic.Int32
	var rendering atomic.Bool
	var displayedCover *flowCover
	var displayedBitmap *ui.Bitmap

	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	suspended := windowHidden(ui.Current())
	viewport := layer.Size()
	ui.Watch(viewport.Get, func(size, _ ui.Size) {
		frameWidth.Store(int32(size.Width))
		frameHeight.Store(int32(size.Height))
	})
	ui.Watch(func() *flowCover { return artwork().flow }, func(next, old *flowCover) {
		if next == nil {
			if old != nil {
				generation.Add(1)
				cover.Store(nil)
				current.Set(nil)
				previous.Set(nil)
				fade.Jump(1)
				previousFade.Jump(0)
				displayedCover = nil
				displayedBitmap = nil
			}
			return
		}
		generation.Add(1)
		cover.Store(next)
	})

	go func() {
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()
		started := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			if suspended.Load() {
				continue
			}
			frameCover := cover.Load()
			width, height := int(frameWidth.Load()), int(frameHeight.Load())
			if frameCover == nil || width <= 0 || height <= 0 || !rendering.CompareAndSwap(false, true) {
				continue
			}
			frameGeneration := generation.Load()
			frame := renderFlowFrame(frameCover, width, height, time.Since(started).Seconds()*2)
			if frame == nil {
				rendering.Store(false)
				continue
			}
			mygo.RunOnMain(func() {
				defer rendering.Store(false)
				if ctx.Err() != nil || suspended.Load() || generation.Load() != frameGeneration {
					return
				}
				if displayedCover != frameCover || displayedBitmap == nil {
					outgoing := current.Peek()
					previous.Set(outgoing)
					bitmap := ui.NewBitmap(frame)
					current.Set(bitmap)
					displayedCover = frameCover
					displayedBitmap = bitmap
					if outgoing == nil {
						fade.Jump(1)
						previousFade.Jump(0)
					} else {
						previousFade.Jump(1)
						fade.Jump(0)
						previousFade.Set(0)
						fade.Set(1)
					}
					return
				}
				displayedBitmap.Update(frame)
			})
		}
	}()

	layer.Children(func() {
		ui.DynamicOn(func() bool { return current.Get() == nil && previous.Get() == nil }, func(empty bool) {
			if empty {
				ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill)).
					Draw(func(p *ui.Painter, bounds ui.Rect) {
						if bounds.Empty() {
							return
						}
						p.FillGradient(bounds, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
							{At: 0, Color: s.Hex("#171b2b")},
							{At: .5, Color: s.Hex("#0a0c14")},
							{At: 1, Color: s.Hex("#05070d")},
						}}, 0)
						p.FillRadialGradient(bounds, ui.RadialGradient{
							Center: ui.Point{X: .5, Y: .18}, Radius: bounds.W * .9,
							Stops: []ui.GradientStop{{At: 0, Color: s.RGBA(0x94, 0x78, 0xff, .28)}, {At: 1, Color: s.Transparent}},
						}, 0)
					})
			}
		})
		ui.Dynamic(func() {
			if bitmap := previous.Get(); bitmap != nil {
				ui.Image(bitmap).Fit(ui.FillBox).IgnoreInput(true).Style(
					s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill),
					ui.LiveOpacity(previousFade),
				)
			}
		})
		ui.Dynamic(func() {
			if bitmap := current.Get(); bitmap != nil {
				ui.Image(bitmap).Fit(ui.FillBox).IgnoreInput(true).Style(
					s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill),
					ui.LiveOpacity(fade),
				)
			}
		})
		ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill)).
			Draw(func(p *ui.Painter, bounds ui.Rect) {
				if bounds.Empty() {
					return
				}
				p.FillGradient(bounds, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
					{At: 0, Color: s.RGBA(5, 7, 13, .45)},
					{At: .5, Color: s.RGBA(5, 7, 13, .56)},
					{At: 1, Color: s.RGBA(5, 7, 13, .88)},
				}}, 0)
			})
	})
}
