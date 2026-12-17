package main

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type lyricFillPiece struct {
	bounds ui.Rect
	rtl    bool
}

func (piece lyricFillPiece) clip(origin ui.Rect, start, end float32) ui.Rect {
	clip := piece.bounds
	start, end = max(0, start), min(clip.W, end)
	if end <= start {
		return ui.Rect{}
	}
	if piece.rtl {
		clip.X += clip.W - end
	} else {
		clip.X += start
	}
	clip.X += origin.X
	clip.Y += origin.Y
	clip.W = end - start
	return clip
}

type lyricFillBand struct {
	start, end, opacity float32
}

const lyricFadeSteps = 5

func lyricFillBands(width, fade, progress float32) [1 + lyricFadeSteps]lyricFillBand {
	// 渐变带从词前移入，从词尾移出，使首尾都能完整过渡。
	front := (width+fade)*progress - fade
	bands := [1 + lyricFadeSteps]lyricFillBand{{end: front, opacity: 1}}
	step := fade / lyricFadeSteps
	for i := range lyricFadeSteps {
		bands[i+1] = lyricFillBand{
			start:   front + float32(i)*step,
			end:     front + float32(i+1)*step,
			opacity: 1 - (float32(i)+.5)/lyricFadeSteps,
		}
	}
	return bands
}

func timedLyricLine(line lyricLine, size float32, align s.Alignment, style s.Attr, glow bool, position func() int64,
	contentColor func() s.Color, active func() bool,
) {
	ctx := ui.Current()
	tint := ui.NewMemo(contentColor)
	playing := ui.NewMemo(active)
	now := ui.NewMemo(func() int64 {
		if playing.Get() {
			return position()
		}
		return 0
	})
	height := ui.NewSignal(size * 1.2)
	var paint lyricFillPainter
	row := ui.Box().Label(line.Text).Role(ui.RoleText).Style(style, s.MinWidth(0), s.Height(height.Get)).
		Draw(func(p *ui.Painter, bounds ui.Rect) {
			if paint != nil && !bounds.Empty() {
				paint(p, bounds, tint.Peek(), playing.Peek(), now.Peek())
			}
		})
	viewport := row.Size()
	type shapeKey struct {
		width float32
		font  string
	}
	ui.Watch(func() shapeKey {
		return shapeKey{viewport.Get().Width, ctx.Theme().Font}
	}, func(key, _ shapeKey) {
		if key.width <= 0 {
			return
		}
		_, rowHeight, draw := shapeLyricFill(line, s.Of(s.Font(key.font), style),
			ui.TextShape{Width: key.width, Align: align}, glow)
		paint = draw
		height.Set(rowHeight)
		row.Repaint()
	})
	ui.Effect(func() {
		tint.Get()
		playing.Get()
		now.Get()
		ctx.Preferences()
		row.Repaint()
	})
}

type lyricFillPainter func(p *ui.Painter, bounds ui.Rect, tint s.Color, active bool, ms int64)

func lyricGlowStrength(word lyricWord) float32 {
	duration := word.EndTimeMS - word.StartTimeMS
	text := strings.TrimSpace(word.Text)
	if duration < 1000 || text == "" {
		return 0
	}
	count := utf8.RuneCountInString(text)
	if (count < 2 || count > 7) && strings.ContainsFunc(text, func(r rune) bool {
		return !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
	}) {
		return 0
	}
	ratio := float64(duration) / 3000
	strength := ratio * ratio * ratio
	if ratio > 1 {
		strength = math.Sqrt(ratio)
	}
	return min(.8, float32(strength*.5))
}

func lyricGlowOpacity(progress float32) float32 {
	if progress <= 0 || progress >= 1 {
		return 0
	}
	return float32(math.Sin(math.Pi * float64(progress)))
}

func shapeLyricFill(line lyricLine, style s.Attr, shape ui.TextShape, glow bool) (width, height float32, paint lyricFillPainter) {
	layout := ui.ShapeRichTextWith([]ui.Span{{Text: line.Text}}, style, shape)
	type wordRange struct {
		word       *lyricWord
		start, end int
		pieces     []lyricFillPiece
		width      float32
		progress   float32
	}
	var words []wordRange
	wordAt := make([]*wordRange, utf8.RuneCountInString(line.Text))
	type glowRun struct {
		start    int
		strength float32
	}
	var glowRuns []glowRun
	var glowSpans []ui.Span
	var hasGlow bool
	offset := 0
	visitLyricFragments(line, func(text string, word *lyricWord) {
		end := offset + utf8.RuneCountInString(text)
		if word != nil {
			words = append(words, wordRange{word: word, start: offset, end: end})
		}
		if glow {
			var strength float32
			if word != nil {
				strength = lyricGlowStrength(*word)
			}
			hasGlow = hasGlow || strength > 0
			glowRuns = append(glowRuns, glowRun{offset, strength})
			glowSpans = append(glowSpans, ui.Span{Text: text})
		}
		offset = end
	})
	for i := range words {
		word := &words[i]
		for runeIndex := word.start; runeIndex < word.end; runeIndex++ {
			wordAt[runeIndex] = word
		}
	}

	for i := range words {
		word := &words[i]
		for _, rect := range layout.Selection(word.start, word.end) {
			var rtl bool
			for _, visualLine := range layout.Lines {
				if visualLine.Y != rect.Y {
					continue
				}
				rtl = visualLine.RTL
				for _, glyph := range visualLine.Glyphs {
					if glyph.Cluster >= word.start && glyph.Cluster < word.end {
						rtl = glyph.RTL
						break
					}
				}
				break
			}
			word.pieces = append(word.pieces, lyricFillPiece{ui.Rect{X: rect.X, Y: rect.Y, W: rect.W, H: rect.H}, rtl})
			word.width += rect.W
		}
	}
	paint = func(p *ui.Painter, bounds ui.Rect, tint s.Color, active bool, ms int64) {
		bright := p.Theme().Resolve(tint)
		dim := bright.Alpha(.60)
		if !active {
			p.Text(layout, bounds.X, bounds.Y, dim)
			return
		}
		reduced := p.Preferences().ReduceMotion
		for i := range words {
			words[i].progress = words[i].word.progress(ms)
		}
		colorAt := func(runeIndex int) (s.Color, bool) {
			if runeIndex < 0 || runeIndex >= len(wordAt) {
				return dim, false
			}
			if word := wordAt[runeIndex]; word != nil {
				if reduced {
					return dim.Mix(bright, word.progress), true
				}
				if word.progress >= 1 {
					return bright, true
				}
			}
			return dim, false
		}
		var glowing bool
		if hasGlow && !reduced {
			em := layout.Params.Style.FontSize()
			for i, run := range glowRuns {
				color, _ := colorAt(run.start)
				look := s.TextColor(color)
				if run.strength > 0 {
					amount := lyricGlowOpacity(wordAt[run.start].progress)
					shadow := bright.Alpha(run.strength * amount)
					if shadow.A > 0 {
						look = s.Of(look, ui.TextShadow(0, 0, em*run.strength*.3, shadow))
						glowing = true
					}
				}
				glowSpans[i].Style = look
			}
		}
		if glowing {
			p.TextSpans(layout, glowSpans, bounds.X, bounds.Y, dim)
		} else {
			p.TextColored(layout, bounds.X, bounds.Y, dim, colorAt)
		}
		if reduced {
			return
		}
		// 叠加到暗色字形后，亮部应与唱完的词具有相同的透明度。
		overlay := bright.Alpha(.40 / (1 - float32(dim.A)/255))
		for i := range words {
			word := &words[i]
			if word.progress <= 0 || word.progress >= 1 || len(word.pieces) == 0 {
				continue
			}
			fade := min(word.width, word.pieces[0].bounds.H*.5)
			bands := lyricFillBands(word.width, fade, word.progress)
			var offset float32
			for _, piece := range word.pieces {
				for _, band := range bands {
					clip := piece.clip(bounds, band.start-offset, band.end-offset)
					if clip.Empty() {
						continue
					}
					color := overlay.Alpha(band.opacity)
					p.Clip(clip, 0, func() {
						p.TextColored(layout, bounds.X, bounds.Y, s.Transparent, func(runeIndex int) (s.Color, bool) {
							return color, runeIndex >= 0 && runeIndex < len(wordAt) && wordAt[runeIndex] == word
						})
					})
				}
				offset += piece.bounds.W
			}
		}
	}
	return layout.Width, layout.Height, paint
}
