package main

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func playerBackdrop(colors func() [4]s.Color) {
	view := ui.Current()
	ui.DynamicOn(colors, func(palette [4]s.Color) {
		var started time.Time
		layer := ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill),
			coverMotion, s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0))).
			Draw(func(p *ui.Painter, bounds ui.Rect) {
				preferences := p.Preferences()
				if bounds.Empty() || preferences.HighContrast {
					return
				}
				radius := max(bounds.W, bounds.H)
				draw := func(center ui.Point, color s.Color, reach float32) {
					p.FillRadialGradient(bounds, ui.RadialGradient{
						Center: center, Radius: reach,
						Stops: []ui.GradientStop{{At: 0, Color: color}, {At: 1, Color: s.Transparent}},
					}, 0)
				}
				if !palette[0].IsSet() {
					draw(ui.Point{X: .5, Y: .18}, s.Hex("#9478ff").Alpha(.18), radius*.65)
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
				for index, color := range palette {
					angle := phase + float64(index)*math.Pi/2
					center := ui.Point{
						X: .24 + .52*float32(index%2) + .17*float32(math.Sin(angle)),
						Y: .20 + .42*float32(index/2) + .16*float32(math.Cos(angle)),
					}
					draw(center, color.Alpha(.48), radius*.62)
				}
				p.FillGradient(bounds, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
					{At: 0, Color: s.RGBA(5, 7, 13, .32)},
					{At: .55, Color: s.RGBA(5, 7, 13, .56)},
					{At: 1, Color: s.RGBA(5, 7, 13, .88)},
				}}, 0)
			})
		ui.Effect(func() {
			view.Preferences()
			layer.Repaint()
		})
	})
}
