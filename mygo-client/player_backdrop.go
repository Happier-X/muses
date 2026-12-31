package main

import (
	"image"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 由界面线程调度帧，后台只计算当前帧。隐藏、尺寸归零或换图时，
// Watch 先取消原计时器，并丢弃尚未交回的旧帧。
func watchBackdropFrames(viewport ui.Reader[ui.Size], cover func() *flowCover, display func(*flowCover, *image.RGBA)) {
	view := ui.Current()
	hidden := view.WindowHidden()
	started := view.Now()
	rendering := false
	type source struct {
		cover  *flowCover
		active bool
	}
	ui.Watch(func() source {
		size := viewport.Get()
		return source{cover(), !hidden.Get() && size.Width >= 1 && size.Height >= 1}
	}, func(next, old source) {
		if next.cover == nil {
			if old.cover != nil {
				display(nil, nil)
			}
			return
		}
		if !next.active {
			return
		}
		const interval = 50 * time.Millisecond
		// Bitmap.Update 替换后才能复用上一帧。换图时另起一组，避免改写淡出中的位图。
		var renderer flowRenderer
		var shown, spare *image.RGBA
		stopped := false
		var cancel, tick func()
		tick = func() {
			cancel = view.After(interval, tick)
			if rendering {
				return
			}
			rendering = true
			size := viewport.Peek()
			phase := view.Now().Sub(started).Seconds() * 2
			go func() {
				frame := renderer.render(next.cover, int(size.Width), int(size.Height), phase, spare)
				view.Post(func() {
					rendering = false
					if !stopped && frame != nil {
						display(next.cover, frame)
						spare, shown = shown, frame
					}
				})
			}()
		}
		cancel = view.After(interval, tick)
		ui.OnCleanup(func() {
			stopped = true
			cancel()
		})
	})
}

// 只在交叉淡化期间保留上一张位图，动画结束后同时卸载对应的图片节点。
type outgoingBackdrop struct {
	bitmap *ui.Signal[*ui.Bitmap]
	fade   *ui.Animated
}

func newOutgoingBackdrop(animation ui.Animation) outgoingBackdrop {
	out := outgoingBackdrop{ui.NewSignal[*ui.Bitmap](nil), ui.NewAnimated(0, animation)}
	ui.Watch(out.fade.Settled, func(done, _ bool) {
		if done && out.fade.Peek() == 0 {
			out.bitmap.Set(nil)
		}
	})
	return out
}

func (out outgoingBackdrop) replace(bitmap *ui.Bitmap) {
	if bitmap == nil {
		out.fade.Jump(0)
	} else {
		out.fade.Jump(1)
		out.fade.Set(0)
		// 禁用动画时不会经历从运行到结束的状态变化。
		if out.fade.Peek() == 0 {
			bitmap = nil
		}
	}
	out.bitmap.Set(bitmap)
}

// playerBackdrop 对齐原版播放页的动态流光背景：从封面取样四乘四色场，
// 每 50 毫秒生成一帧低分辨率色场，切换封面时用 500 毫秒交叉淡化。
func playerBackdrop(artwork func() trackArtwork, opacity func() float32) {
	layer := ui.Box().Style(
		s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill),
		s.Background(s.Hex("#05070d")), s.Overflow(s.Clip), ui.LiveOpacity(opacity),
	)
	current := ui.NewSignal[*ui.Bitmap](nil)
	fadeAnimation := ui.Animation{
		Duration: 500 * time.Millisecond, Ease: ui.CubicBezier(0, 0, .58, 1), NonMotion: true,
	}
	fade := ui.NewAnimated(1, fadeAnimation)
	previous := newOutgoingBackdrop(fadeAnimation)

	var displayedCover *flowCover
	watchBackdropFrames(layer.Size(), func() *flowCover { return artwork().flow }, func(next *flowCover, frame *image.RGBA) {
		if next == nil {
			current.Set(nil)
			previous.replace(nil)
			fade.Jump(1)
			displayedCover = nil
			return
		}
		outgoing := current.Peek()
		if displayedCover == next {
			outgoing.Update(frame)
			return
		}
		displayedCover = next
		previous.replace(outgoing)
		current.Set(ui.NewBitmap(frame))
		if outgoing == nil {
			fade.Jump(1)
		} else {
			fade.Jump(0)
			fade.Set(1)
		}
	})

	layer.Children(func() {
		ui.DynamicOn(func() bool { return current.Get() == nil }, func(empty bool) {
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
			if bitmap := previous.bitmap.Get(); bitmap != nil {
				ui.Image(bitmap).Fit(ui.FillBox).IgnoreInput(true).Style(
					s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill),
					ui.LiveOpacity(previous.fade),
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
