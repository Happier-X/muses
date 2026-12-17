package main

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type playerBackdropLook struct {
	lights          [4]s.Color
	fallback, shade float32
}

func backdropLook(colors [4]s.Color) playerBackdropLook {
	if !colors[0].IsSet() {
		return playerBackdropLook{fallback: 1}
	}
	return playerBackdropLook{lights: colors, shade: 1}
}

func (look playerBackdropLook) mix(to playerBackdropLook, fraction float32) playerBackdropLook {
	if fraction <= 0 {
		return look
	}
	if fraction >= 1 {
		return to
	}
	for i, light := range look.lights {
		next := to.lights[i]
		if light.A == 0 {
			light = next.Alpha(0)
		}
		if next.A == 0 {
			next = light.Alpha(0)
		}
		look.lights[i] = light.Mix(next, fraction)
	}
	look.fallback += (to.fallback - look.fallback) * fraction
	look.shade += (to.shade - look.shade) * fraction
	return look
}

func playerBackdrop(colors func() [4]s.Color) {
	view := ui.Current()
	to := backdropLook(ui.Untrack(colors))
	from := to
	fade := ui.NewAnimated(1, ui.Animation{Duration: 500 * time.Millisecond, Ease: ui.Linear})
	var started time.Time
	layer := ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill)).
		Draw(func(p *ui.Painter, bounds ui.Rect) {
			preferences := p.Preferences()
			if bounds.Empty() || preferences.HighContrast {
				return
			}
			look := to
			if !preferences.ReduceMotion && fade.Peek() < 1 {
				look = from.mix(to, fade.Peek())
			}
			radius := max(bounds.W, bounds.H)
			draw := func(center ui.Point, color s.Color, reach float32) {
				p.FillRadialGradient(bounds, ui.RadialGradient{
					Center: center, Radius: reach,
					Stops: []ui.GradientStop{{At: 0, Color: color}, {At: 1, Color: s.Transparent}},
				}, 0)
			}
			if look.fallback > 0 {
				draw(ui.Point{X: .5, Y: .18}, s.Hex("#9478ff").Alpha(.18*look.fallback), radius*.65)
			}
			if look.shade <= 0 {
				return
			}
			var phase float64
			if preferences.ReduceMotion {
				started = time.Time{}
			} else {
				now := p.Now()
				if started.IsZero() {
					started = now
				}
				phase = now.Sub(started).Seconds() * .65
				p.RepaintAfter(50 * time.Millisecond)
			}
			for index, color := range look.lights {
				angle := phase + float64(index)*math.Pi/2
				center := ui.Point{
					X: .24 + .52*float32(index%2) + .17*float32(math.Sin(angle)),
					Y: .20 + .42*float32(index/2) + .16*float32(math.Cos(angle)),
				}
				draw(center, color.Alpha(.48), radius*.62)
			}
			p.FillGradient(bounds, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{At: 0, Color: s.RGBA(5, 7, 13, .32*look.shade)},
				{At: .55, Color: s.RGBA(5, 7, 13, .56*look.shade)},
				{At: 1, Color: s.RGBA(5, 7, 13, .88*look.shade)},
			}}, 0)
		})
	ui.Watch(colors, func(palette, _ [4]s.Color) {
		next := backdropLook(palette)
		if next == to {
			return
		}
		from = from.mix(to, fade.Peek())
		to = next
		fade.Jump(0)
		fade.Set(1)
		layer.Repaint()
	})
	ui.Effect(func() {
		view.Preferences()
		fade.Get()
		layer.Repaint()
	})
}
