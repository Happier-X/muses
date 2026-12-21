package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type playerOverlay struct {
	mounted  *ui.Signal[bool]
	progress *ui.Animated
	anchor   ui.Rect
	compact  bool
}

func newPlayerOverlay() *playerOverlay {
	player := &playerOverlay{mounted: ui.NewSignal(false), progress: ui.NewAnimated(0, playerMotion)}
	ui.Watch(player.progress.Get, func(value, _ float32) {
		if value <= 0 && player.progress.Target() == 0 {
			player.mounted.Set(false)
		}
	})
	return player
}

func (player *playerOverlay) open(anchor ui.Rect, compact bool) {
	player.anchor = anchor
	player.compact = compact
	player.mounted.Set(true)
	player.progress.Set(1)
}

func (player *playerOverlay) close() {
	if player.progress.Peek() == 0 {
		player.mounted.Set(false)
	}
	player.progress.Set(0)
}

func (v *screen) immersivePlayer(artwork func(string) trackArtwork, openQueue func(), player *playerOverlay) {
	window := ui.Current().Size()
	safe := ui.Current().SafeArea()
	titleHeight := float32(0)
	if v.windowMaximized != nil {
		titleHeight = desktopTitleBarHeight
	}
	ui.DynamicOn(player.mounted.Get, func(mounted bool) {
		if !mounted {
			return
		}
		ui.Overlay(func() {
			ui.Box().Modal().OverlayShortcut(0, ui.KeyEscape, player.close).
				OverlayShortcut(0, ui.KeyBack, player.close).
				Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill),
					s.Background(func() s.Color { return s.RGBA(0, 0, 0, .28*player.progress.Get()) })).Children(func() {
				ui.Box().Style(s.Position(s.Absolute), s.Overflow(s.Clip), s.Background(s.Palette.Surface),
					s.Left(func() float32 { return player.anchor.X * (1 - player.progress.Get()) }),
					s.Top(func() float32 { return player.anchor.Y + (titleHeight-player.anchor.Y)*player.progress.Get() }),
					s.Width(func() float32 {
						return player.anchor.W + (window.Get().Width-player.anchor.W)*player.progress.Get()
					}),
					s.Height(func() float32 {
						return player.anchor.H + (window.Get().Height-titleHeight-player.anchor.H)*player.progress.Get()
					}),
					s.Radius(func() float32 { return 28 * (1 - player.progress.Get()) }),
				).Children(func() {
					ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0),
						s.Width(func() float32 { return window.Get().Width }), s.Height(func() float32 { return window.Get().Height - titleHeight }),
						s.Dynamic(func() s.Attr { return s.Padding(safe.Get().Top, 0, safe.Get().Bottom, 0) }),
						s.Opacity(func() float32 { return min(1, player.progress.Get()*1.6) }),
					).Children(func() { v.detail(artwork, openQueue, player) })
					ui.Box().Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Width(s.Fill),
						s.Opacity(func() float32 { return max(0, 1-player.progress.Get()*2.5) }),
					).Hidden(func() bool { return player.progress.Get() >= .4 }).Children(func() {
						v.miniPlayerBar(artwork, openQueue, player.compact, nil)
					})
				})
				if v.windowMaximized != nil {
					ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill)).
						Children(func() { desktopTitleBar(v.window, v.windowMaximized) })
				}
			})
		})
	})
}
