package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func desktopLyricMarquee(label string, font func() float32, weight s.Attr, spans func() []ui.Span) {
	shadow := ui.TextShadow(0, .75, 3, s.RGBA(0, 0, 0, .55))
	fontSize := ui.NewMemo(font)
	paintSpans := ui.NewMemoFunc(func() []ui.Span {
		runs := spans()
		for i := range runs {
			runs[i].Text = marqueeLineBreaks.Replace(runs[i].Text)
			runs[i].Style = s.Of(runs[i].Style, shadow)
		}
		return runs
	}, nil)

	var motion marqueeMotion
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
			offset, repeat := motion.offset(p, r.W, layout.Width)
			x := r.X - offset
			if layout.Width <= r.W {
				x += (r.W - layout.Width) / 2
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
