package main

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

var playerControlsMask = shader.MustCompile(`
package main
var RevealY float
func ColorEffect(pos vec2, color vec4) vec4 {
    return color * clamp((pos.y - RevealY) / 18.0, 0.0, 1.0)
}
`)

type playerControlsReveal struct {
	start func() float32
}

func (playerControlsReveal) EffectMargin() ui.Point { return ui.Point{} }

func (reveal playerControlsReveal) PaintEffect(p *ui.Painter, box ui.Rect, content *ui.Bitmap, inset ui.Point) {
	playerControlsMask.Effect(shader.Options{Uniforms: map[string]any{"RevealY": reveal.start()}}).
		PaintEffect(p, box, content, inset)
}

func bindPlayerControlsReveal(layer ui.Element, player *playerOverlay, coverBottom func() float32) {
	effect := playerControlsReveal{start: func() float32 { return coverBottom() + 8 - layer.Bounds().Y }}
	ui.Watch(func() bool { return player.progress.Get() < 1 }, func(moving, _ bool) {
		if moving {
			layer.Effect(effect)
		} else {
			layer.Effect(nil)
		}
	})
	ui.Watch(player.progress.Get, func(_, _ float32) { layer.Repaint() })
}

var (
	playerOpenAnimation      = ui.Animation{Duration: 380 * time.Millisecond, Ease: ui.CubicBezier(.4, 0, .2, 1)}
	playerCloseAnimation     = ui.Animation{Duration: 300 * time.Millisecond, Ease: ui.CubicBezier(.4, 0, .2, 1)}
	playerDragCloseAnimation = ui.Animation{Spring: ui.SpringOptions{Mass: 1, Stiffness: 675, Damping: 2 * math.Sqrt(675)}}
)

type playerOverlay struct {
	mounted     *ui.Signal[bool]
	progress    *ui.Animated
	anchor      ui.Rect
	compact     bool
	panel       ui.Element
	titleHeight float32
	miniLyric   func() miniLyricSubtitle
}

func (player *playerOverlay) coversStatusBar() bool {
	return player.mounted.Get() && player.progress.Get() >= 0.9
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

func (player *playerOverlay) collapseOffsetY() float32 {
	return (player.anchor.Y - player.titleHeight) * (1 - player.progress.Get())
}

func (player *playerOverlay) artworkPose(stage ui.Element, side float32) s.Transform {
	remaining := 1 - player.progress.Get()
	if remaining <= 0 || side <= 0 {
		return s.Transform{Scale: 1}
	}
	panel, target := player.panel.LayoutBounds(), stage.LayoutBounds()
	if panel.Empty() || target.Empty() {
		return s.Transform{Scale: 1}
	}
	coverSize := miniPlayerCoverSize(player.compact)
	// 面板本身已经移动，封面只需补足相对于面板的位移。
	return s.Transform{
		X:       (12 + coverSize/2 - (target.X - panel.X + target.W/2)) * remaining,
		Y:       (player.anchor.H/2 - (target.Y - panel.Y + target.H/2)) * remaining,
		Scale:   1 + (coverSize/side-1)*remaining,
		OriginX: s.Frac(.5), OriginY: s.Frac(.5),
	}
}

func (v *screen) immersivePlayer(artwork func(string) trackArtwork, openQueue func(), player *playerOverlay) {
	window := ui.Current().Size()
	safe := ui.Current().SafeArea()
	titleHeight := float32(0)
	if v.windowMaximized != nil {
		titleHeight = desktopTitleBarHeight
	}
	player.titleHeight = titleHeight
	ui.DynamicOn(player.mounted.Get, func(mounted bool) {
		if !mounted {
			return
		}
		ui.Overlay(func() {
			ui.Box().Modal().OverlayShortcut(0, ui.KeyEscape, player.close).
				OverlayShortcut(0, ui.KeyBack, player.close).
				Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill),
					s.Background(func() s.Color { return s.RGBA(0, 0, 0, .28*player.progress.Get()) })).Children(func() {
				panel := ui.Box().Style(s.Position(s.Absolute), s.Overflow(s.Clip), s.Background(s.Palette.Surface),
					s.Left(func() float32 { return player.anchor.X * (1 - player.progress.Get()) }),
					s.Top(func() float32 { return player.anchor.Y + (titleHeight-player.anchor.Y)*player.progress.Get() }),
					s.Width(func() float32 {
						return player.anchor.W + (window.Get().Width-player.anchor.W)*player.progress.Get()
					}),
					s.Height(func() float32 {
						return player.anchor.H + (window.Get().Height-titleHeight-player.anchor.H)*player.progress.Get()
					}),
					s.Radius(func() float32 { return 28 * (1 - player.progress.Get()) }),
				)
				player.panel = panel
				panel.Children(func() {
					ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0),
						s.Width(func() float32 { return window.Get().Width }), s.Height(func() float32 { return window.Get().Height - titleHeight }),
						s.Dynamic(func() s.Attr { return s.Padding(safe.Get().Top, 0, safe.Get().Bottom, 0) }),
					).Children(func() { v.detail(artwork, openQueue, player) })
					ui.Box().Style(s.Position(s.Absolute),
						s.Left(func() float32 { return player.anchor.X * player.progress.Get() }),
						s.Top(func() float32 { return player.anchor.Y - titleHeight - player.collapseOffsetY() }),
						s.Width(player.anchor.W), s.Height(player.anchor.H),
						s.Opacity(func() float32 { return max(0, 1-player.progress.Get()/.16) }),
					).Hidden(func() bool { return player.progress.Get() >= .16 }).IgnoreInput(true).Children(func() {
						v.miniPlayerBar(artwork, openQueue, player.compact, player, true)
					})
				})
				if v.windowMaximized == nil {
					ui.Box().IgnoreInput(true).Hidden(func() bool { return !player.coversStatusBar() }).
						Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill),
							s.Height(func() float32 { return safe.Get().Top }), s.Background(s.Hex("#05070d")))
				}
				if v.windowMaximized != nil {
					ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill)).
						Children(func() { desktopTitleBar(v.window, v.windowMaximized) })
				}
			})
		})
	})
}
