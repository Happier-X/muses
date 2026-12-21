package main

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	playerOpenAnimation      = ui.Animation{Duration: 380 * time.Millisecond, Ease: ui.CubicBezier(.4, 0, .2, 1)}
	playerCloseAnimation     = ui.Animation{Duration: 300 * time.Millisecond, Ease: ui.CubicBezier(.4, 0, .2, 1)}
	playerDragCloseAnimation = ui.Animation{Spring: ui.SpringOptions{Mass: 1, Stiffness: 675, Damping: 2 * math.Sqrt(675)}}
)

type playerOverlay struct {
	mounted  *ui.Signal[bool]
	progress *ui.Animated
	anchor   ui.Rect
	compact  bool
}

func newPlayerOverlay() *playerOverlay {
	player := &playerOverlay{mounted: ui.NewSignal(false), progress: ui.NewAnimated(0, playerOpenAnimation)}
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
	player.progress.Animate(0, playerCloseAnimation)
}

func (player *playerOverlay) settleDrag(collapse bool) {
	player.progress.Stop()
	if collapse {
		player.progress.Animate(0, playerDragCloseAnimation)
	} else {
		player.progress.Animate(1, playerMotion)
	}
}

func (player *playerOverlay) backgroundAlpha() float32 { return min(1, player.progress.Get()/.25) }

func (player *playerOverlay) contentAlpha() float32 {
	return min(1, max(0, (player.progress.Get()-.05)/.2))
}

func (player *playerOverlay) headingAlpha() float32 {
	return min(1, max(0, (player.progress.Get()-.75)/.25))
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
					).Children(func() { v.detail(artwork, openQueue, player) })
					ui.Box().Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Width(s.Fill),
						s.Opacity(func() float32 { return max(0, 1-player.progress.Get()/.16) }),
					).Hidden(func() bool { return player.progress.Get() >= .16 }).IgnoreInput(true).Children(func() {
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
