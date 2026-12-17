package main

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var marqueeLineBreaks = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

type marqueeMotion struct {
	started                  time.Time
	viewportWidth, textWidth float32
}

func (m *marqueeMotion) offset(p *ui.Painter, viewportWidth, textWidth float32) (offset, repeat float32) {
	const delay, speed = 1200 * time.Millisecond, 30
	if textWidth <= viewportWidth || p.Preferences().ReduceMotion {
		*m = marqueeMotion{}
		return 0, 0
	}
	now := p.Now()
	if m.started.IsZero() || m.viewportWidth != viewportWidth || m.textWidth != textWidth {
		*m = marqueeMotion{now, viewportWidth, textWidth}
	}
	repeat = textWidth + viewportWidth/3
	travel := time.Duration(float64(repeat) / speed * float64(time.Second))
	elapsed := now.Sub(m.started) % (delay + travel)
	if elapsed < delay {
		p.RepaintAfter(delay - elapsed)
		return 0, repeat
	}
	p.AnimationFrame()
	return float32((elapsed - delay).Seconds() * speed), repeat
}

func songRowText(text string, size, height float32, color func() s.Color, playing func() bool, sizing s.Attr) {
	ctx := ui.Current()
	ui.DynamicOn(func() bool { return playing() && !ctx.Preferences().ReduceMotion }, func(scroll bool) {
		if !scroll {
			ui.Text(text).Style(sizing, s.MinWidth(0), s.FontSize(size), s.LineHeight(height/size),
				s.SingleLine(true), s.TextColor(color))
			return
		}
		line := marqueeLineBreaks.Replace(text)
		layout := ctx.ShapeText(line, s.Of(s.Font(ctx.Theme().Font), s.FontSize(size)), 0)
		tint := ui.NewMemo(color)
		var motion marqueeMotion
		row := ui.Box().Label(text).Role(ui.RoleText).
			Style(s.Width(layout.Width), sizing, s.MaxWidth(s.Fill), s.MinWidth(0), s.Height(height)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				if r.Empty() {
					return
				}
				offset, repeat := motion.offset(p, r.W, layout.Width)
				x, y := r.X-offset, r.Y+(r.H-layout.Height)/2
				p.Clip(r, 0, func() {
					p.Text(layout, x, y, tint.Peek())
					if repeat > 0 && x+repeat < r.X+r.W {
						p.Text(layout, x+repeat, y, tint.Peek())
					}
				})
			})
		ui.Effect(func() {
			tint.Get()
			row.Repaint()
		})
	})
}
