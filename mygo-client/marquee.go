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
	repeatingText(text, size, height, color, playing, sizing, s.Attr{})
}

func repeatingText(text string, size, height float32, color func() s.Color, enabled func() bool, sizing, typography s.Attr) {
	ctx := ui.Current()
	ui.DynamicOn(func() bool { return enabled() && !ctx.Preferences().ReduceMotion }, func(scroll bool) {
		if !scroll {
			ui.Text(text).Style(sizing, typography, s.MinWidth(0), s.FontSize(size), s.LineHeight(height/size),
				s.SingleLine(true), s.TextColor(color))
			return
		}
		var motion marqueeMotion
		drawMarqueeText(text, size, height, color, sizing, typography, motion.offset, nil)
	})
}

func timedLyricText(text string, size, height float32, color func() s.Color, progress func() float32) {
	ctx := ui.Current()
	ui.DynamicOn(func() bool { return ctx.Preferences().ReduceMotion }, func(reduced bool) {
		if reduced {
			ui.Text(text).Style(s.Width(s.Fill), s.FontSize(size), s.LineHeight(height/size), s.SingleLine(true), s.TextColor(color))
			return
		}
		value := ui.NewMemo(progress)
		drawMarqueeText(text, size, height, color, s.Width(s.Fill), s.Attr{},
			func(_ *ui.Painter, width, textWidth float32) (float32, float32) {
				return max(0, textWidth-width) * value.Peek(), 0
			}, func() { value.Get() })
	})
}

func timedLyricProgress(elapsed, duration int64) float32 {
	lead, tail := min(int64(500), duration/8), min(int64(800), duration/8)
	travel := max(1, duration-lead-tail)
	return float32(min(travel, max(0, elapsed-lead))) / float32(travel)
}

func drawMarqueeText(text string, size, height float32, color func() s.Color, sizing, typography s.Attr,
	offsetFor func(*ui.Painter, float32, float32) (float32, float32), trackProgress func(),
) {
	ctx := ui.Current()
	hidden := ctx.WindowHidden()
	line := marqueeLineBreaks.Replace(text)
	layout := ctx.ShapeText(line, s.Of(s.Font(ui.Untrack(ctx.Theme).Font), s.FontSize(size), typography), 0)
	tint := ui.NewMemo(color)
	row := ui.Box().Label(text).Role(ui.RoleText).
		Style(s.Width(layout.Width), sizing, s.MaxWidth(s.Fill), s.MinWidth(0), s.Height(height)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			if r.Empty() || hidden.Peek() {
				return
			}
			offset, repeat := offsetFor(p, r.W, layout.Width)
			x, y := r.X-offset, r.Y+(r.H-layout.Height)/2
			p.Clip(r, 0, func() {
				p.Text(layout, x, y, tint.Peek())
				if repeat > 0 && x+repeat < r.X+r.W {
					p.Text(layout, x+repeat, y, tint.Peek())
				}
			})
		})
	viewport := row.Size()
	ui.Effect(func() {
		if hidden.Get() {
			return
		}
		tint.Get()
		if trackProgress != nil && viewport.Get().Width < layout.Width {
			trackProgress()
		}
		row.Repaint()
	})
}
