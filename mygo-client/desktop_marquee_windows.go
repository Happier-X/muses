package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func desktopLyricMarquee(line lyricLine, font func() float32, weight s.Attr, tint func() s.Color, position func() int64) {
	ctx := ui.Current()
	fontSize := ui.NewMemo(font)
	color := ui.NewMemo(tint)
	now := ui.NewMemo(func() int64 {
		if len(line.Syllables) > 0 {
			return position()
		}
		return 0
	})
	type desktopLyricLayout struct {
		width, height float32
		paint         lyricFillPainter
	}
	options := lyricFillOptions{
		singleLine: true,
		unsung:     s.RGBA(255, 255, 255, .45),
		shadow:     ui.TextShadow(0, .75, 3, s.RGBA(0, 0, 0, .55)),
	}
	layout := ui.NewMemoFunc(func() desktopLyricLayout {
		look := s.Of(s.Font(ctx.Theme().Font), s.FontSize(fontSize.Get()), weight)
		width, height, paint := shapeLyricFill(line, look, ui.TextShape{}, options)
		return desktopLyricLayout{width, height, paint}
	}, nil)

	var motion marqueeMotion
	row := ui.Box().Role(ui.RoleText).Label(line.Text).
		Style(s.Width(s.Fill), s.Height(func() float32 { return fontSize.Get() + 6 })).
		Draw(func(p *ui.Painter, r ui.Rect) {
			if r.Empty() {
				return
			}
			shaped := layout.Peek()
			offset, repeat := motion.offset(p, r.W, shaped.width)
			bounds := ui.Rect{X: r.X - offset, Y: r.Y + (r.H-shaped.height)/2, W: shaped.width, H: shaped.height}
			if shaped.width <= r.W {
				bounds.X += (r.W - shaped.width) / 2
			}
			p.Clip(r, 0, func() {
				tint, ms := color.Peek(), now.Peek()
				shaped.paint(p, bounds, tint, true, ms)
				if repeat > 0 && bounds.X+repeat < r.X+r.W {
					bounds.X += repeat
					shaped.paint(p, bounds, tint, true, ms)
				}
			})
		})
	ui.Effect(func() {
		layout.Get()
		color.Get()
		now.Get()
		ctx.Preferences()
		row.Repaint()
	})
}
