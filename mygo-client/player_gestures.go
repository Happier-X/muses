package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func playerPager(lyrics *ui.Signal[bool], showCover, showLyrics func()) {
	viewport := ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Overflow(s.Clip))
	size := viewport.Size()
	limits := &ui.Rect{}
	offset := ui.NewSignal(ui.Point{})
	shown := ui.NewSignal(ui.Point{})
	viewport.Children(func() {
		ui.Row().Style(s.Width(s.Percent(200)), s.Height(s.Fill), s.Align(s.Stretch)).Draggable(offset, ui.DraggableOptions{
			Axis: s.Horizontal, Bounds: limits, Rigid: true, Animation: playerMotion, Shown: shown,
			Snap: func(projected ui.Point) ui.Point {
				width := size.Get().Width
				toLyrics := width > 0 && projected.X < -width/2
				lyrics.Set(toLyrics)
				if toLyrics {
					return ui.Point{X: -width}
				}
				return ui.Point{}
			},
		}).Children(func() {
			panel := s.Of(s.Width(s.Percent(50)), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center))
			ui.Column().Style(panel).Children(showCover)
			ui.Column().Style(panel).Children(func() {
				ui.DynamicOn(func() bool { return lyrics.Get() || shown.Get().X < -1 }, func(visible bool) {
					if visible {
						showLyrics()
					}
				})
			})
		})
	})
	ui.Effect(func() {
		width := size.Get().Width
		*limits = ui.Rect{X: -width, W: width}
		if lyrics.Get() {
			offset.Set(ui.Point{X: -width})
		} else {
			offset.Set(ui.Point{})
		}
	})
}

func attachPlayerDismiss(page ui.Element, router *ui.Router) {
	size := page.Size()
	limits := &ui.Rect{}
	ui.Effect(func() { limits.H = size.Get().Height })
	var dismiss bool
	page.Draggable(nil, ui.DraggableOptions{
		Axis: s.Vertical, Bounds: limits, Rigid: true, Animation: playerMotion,
		Snap: func(projected ui.Point) ui.Point {
			threshold := min(160, max(96, size.Get().Height*0.18))
			dismiss = projected.Y >= threshold
			return ui.Point{}
		},
		OnDragEnd: func(ui.Point) {
			if dismiss && router.Path() == "/player" {
				router.Back()
			}
			dismiss = false
		},
	})
}
