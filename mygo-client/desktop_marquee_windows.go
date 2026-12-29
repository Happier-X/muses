package main

import (
	"slices"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func desktopWordsMatch(text string, words []lyricWord) bool {
	for _, word := range words {
		var ok bool
		text, ok = strings.CutPrefix(text, word.Text)
		if !ok {
			return false
		}
	}
	return text == ""
}

func desktopTimedLyric(line lyricLine) lyricLine {
	// 常见的完全匹配无需拼接整行。只有不匹配时才尝试裁掉首尾空白。
	if !desktopWordsMatch(line.Text, line.Syllables) {
		line.Syllables = trimDesktopWords(line)
	}
	if !slices.ContainsFunc(line.Syllables, func(word lyricWord) bool {
		return word.Text != "" && word.EndTimeMS >= word.StartTimeMS
	}) {
		line.Syllables = nil
	}
	return line
}

func trimDesktopWords(line lyricLine) []lyricWord {
	var joined strings.Builder
	for _, word := range line.Syllables {
		joined.WriteString(word.Text)
	}
	raw := joined.String()
	if strings.TrimSpace(raw) != line.Text {
		return nil
	}
	start := len(raw) - len(strings.TrimLeftFunc(raw, unicode.IsSpace))
	end := start + len(line.Text)
	words := make([]lyricWord, 0, len(line.Syllables))
	var cursor int
	for _, word := range line.Syllables {
		next := cursor + len(word.Text)
		from, to := max(start, cursor), min(end, next)
		if from < to {
			word.Text = line.Text[from-start : to-start]
			words = append(words, word)
		}
		cursor = next
	}
	return words
}

func desktopLyricMarquee(line lyricLine, font func() float32, weight s.Attr, tint func() s.Color, position func() int64) {
	ctx := ui.Current()
	hidden := ctx.WindowHidden()
	fontSize := ui.NewMemo(font)
	color := ui.NewMemo(tint)
	// 当前行由外层选择，逐字高亮结束后长行仍由跑马灯独立推进。
	now := lyricPaintClock(line.Syllables, position, func() bool { return !hidden.Get() })
	type desktopLyricLayout struct {
		width, height float32
		paint         lyricFillPainter
	}
	options := lyricFillOptions{
		singleLine:   true,
		orderedWords: true,
		unsung:       s.RGBA(255, 255, 255, .45),
		shadow:       ui.TextShadow(0, .75, 3, s.RGBA(0, 0, 0, .55)),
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
			if r.Empty() || hidden.Peek() {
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
		if hidden.Get() {
			return
		}
		layout.Get()
		color.Get()
		now.Get()
		ctx.Preferences()
		row.Repaint()
	})
}
