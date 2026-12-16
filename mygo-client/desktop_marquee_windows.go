package main

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	desktopMarqueeDelay = 1200 * time.Millisecond
	desktopMarqueeSpeed = 30 // 每秒移动的逻辑像素
)

var desktopMarqueeLineBreaks = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

func desktopLyricMarquee(label string, font func() float32, weight s.Attr, spans func() []ui.Span) {
	shadow := ui.TextShadow(0, .75, 3, s.RGBA(0, 0, 0, .55))
	fontSize := ui.NewMemo(font)
	paintSpans := ui.NewMemoFunc(func() []ui.Span {
		runs := spans()
		for i := range runs {
			runs[i].Text = desktopMarqueeLineBreaks.Replace(runs[i].Text)
			runs[i].Style = s.Of(runs[i].Style, shadow)
		}
		return runs
	}, nil)

	var started time.Time
	var lastWidth, lastTextWidth float32
	row := ui.Box().Role(ui.RoleText).Label(label).
		Style(s.Width(s.Fill), s.Height(func() float32 { return fontSize.Get() + 6 })).
		Draw(func(p *ui.Painter, r ui.Rect) {
			if r.Empty() {
				return
			}
			runs := paintSpans.Peek()
			look := s.Of(s.Font(p.Theme().Font), s.FontSize(fontSize.Peek()), weight)
			layout := ui.ShapeRichText(runs, look, 0)
			y := r.Y + (r.H-layout.Height)/2
			x := r.X
			repeat := float32(0)
			switch {
			case layout.Width <= r.W:
				started = time.Time{}
				x += (r.W - layout.Width) / 2
			case p.Preferences().ReduceMotion:
				started = time.Time{}
			default:
				now := p.Now()
				if started.IsZero() || lastWidth != r.W || lastTextWidth != layout.Width {
					started = now
					lastWidth, lastTextWidth = r.W, layout.Width
				}
				repeat = layout.Width + r.W/3
				travel := time.Duration(float64(repeat) / desktopMarqueeSpeed * float64(time.Second))
				elapsed := now.Sub(started) % (desktopMarqueeDelay + travel)
				if elapsed < desktopMarqueeDelay {
					p.RepaintAfter(desktopMarqueeDelay - elapsed)
				} else {
					x -= float32((elapsed - desktopMarqueeDelay).Seconds() * desktopMarqueeSpeed)
					p.AnimationFrame()
				}
			}
			p.Clip(r, 0, func() {
				p.TextSpans(layout, runs, x, y, s.Palette.Text)
				if repeat > 0 && x+repeat < r.X+r.W {
					p.TextSpans(layout, runs, x+repeat, y, s.Palette.Text)
				}
			})
		})
	ui.Effect(func() {
		paintSpans.Get()
		row.Repaint()
	})
}
