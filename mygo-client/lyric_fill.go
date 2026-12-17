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
	line   int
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

func timedLyricLine(line lyricLine, size float32, align s.Alignment, style s.Attr, motion bool, position func() int64,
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
			ui.TextShape{Width: key.width, Align: align}, motion)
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

func lyricWordPose(progress, em, strength float32, center ui.Point) ui.Matrix {
	envelope := lyricGlowOpacity(progress)
	scale := 1 + .12*min(1, strength*2)*envelope
	return ui.Matrix{
		A: scale, D: scale,
		X: (1 - scale) * center.X,
		Y: (1-scale)*center.Y - .05*em*envelope,
	}
}

func shapeLyricFill(line lyricLine, style s.Attr, shape ui.TextShape, motion bool) (width, height float32, paint lyricFillPainter) {
	layout := ui.ShapeRichTextWith([]ui.Span{{Text: line.Text}}, style, shape)
	type wordRange struct {
		word       *lyricWord
		start, end int
		pieces     []lyricFillPiece
		width      float32
		progress   float32
		glow       float32
		spans      [3]ui.Span
	}
	var words []wordRange
	wordAt := make([]*wordRange, utf8.RuneCountInString(line.Text))
	offset, byteOffset := 0, 0
	visitLyricFragments(line, func(text string, word *lyricWord) {
		end := offset + utf8.RuneCountInString(text)
		byteEnd := byteOffset + len(text)
		if word != nil {
			timed := wordRange{word: word, start: offset, end: end}
			if motion {
				timed.glow = lyricGlowStrength(*word)
				if timed.glow > 0 {
					timed.spans[0].Text = line.Text[:byteOffset]
					timed.spans[1].Text = text
					timed.spans[2].Text = line.Text[byteEnd:]
				}
			}
			words = append(words, timed)
		}
		offset, byteOffset = end, byteEnd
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
			for index, visualLine := range layout.Lines {
				if visualLine.Y != rect.Y {
					continue
				}
				rtl := visualLine.RTL
				for _, glyph := range visualLine.Glyphs {
					if glyph.Cluster >= word.start && glyph.Cluster < word.end {
						rtl = glyph.RTL
						break
					}
				}
				word.pieces = append(word.pieces, lyricFillPiece{
					bounds: ui.Rect{X: rect.X, Y: rect.Y, W: rect.W, H: rect.H},
					rtl:    rtl, line: index,
				})
				word.width += rect.W
				break
			}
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
		p.TextColored(layout, bounds.X, bounds.Y, dim, func(runeIndex int) (s.Color, bool) {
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
				if motion && word.progress > 0 && len(word.pieces) > 0 {
					return s.Transparent, true
				}
			}
			return dim, false
		})
		if reduced {
			return
		}
		// 叠加到暗色字形后，亮部应与唱完的词具有相同的透明度。
		overlay := bright.Alpha(.40 / (1 - float32(dim.A)/255))
		em := layout.Params.Style.FontSize()
		for i := range words {
			word := &words[i]
			if word.progress <= 0 || word.progress >= 1 || len(word.pieces) == 0 {
				continue
			}
			fade := min(word.width, word.pieces[0].bounds.H*.5)
			bands := lyricFillBands(word.width, fade, word.progress)
			var offset float32
			for first := 0; first < len(word.pieces); {
				piece := word.pieces[first]
				left, right := piece.bounds.X, piece.bounds.X+piece.bounds.W
				last := first + 1
				for last < len(word.pieces) && word.pieces[last].line == piece.line {
					part := word.pieces[last].bounds
					left, right = min(left, part.X), max(right, part.X+part.W)
					last++
				}
				// 只绘制该词在这一排的字形，换行的词分别围绕各排中心缩放。
				partLayout := *layout
				partLayout.Lines = layout.Lines[piece.line : piece.line+1]
				drawWord := func(color s.Color) {
					p.TextColored(&partLayout, bounds.X, bounds.Y, s.Transparent, func(runeIndex int) (s.Color, bool) {
						return color, runeIndex >= 0 && runeIndex < len(wordAt) && wordAt[runeIndex] == word
					})
				}
				draw := func() {
					if motion {
						shadow := bright.Alpha(word.glow * lyricGlowOpacity(word.progress))
						if shadow.A > 0 {
							word.spans[1].Style = s.Of(s.TextColor(dim), ui.TextShadow(0, 0, em*word.glow*.3, shadow))
							p.TextSpans(&partLayout, word.spans[:], bounds.X, bounds.Y, s.Transparent)
						} else {
							drawWord(dim)
						}
					}
					for _, part := range word.pieces[first:last] {
						for _, band := range bands {
							clip := part.clip(bounds, band.start-offset, band.end-offset)
							if !clip.Empty() {
								p.Clip(clip, 0, func() { drawWord(overlay.Alpha(band.opacity)) })
							}
						}
						offset += part.bounds.W
					}
				}
				if motion {
					center := ui.Point{X: bounds.X + (left+right)/2, Y: bounds.Y + piece.bounds.Y + piece.bounds.H/2}
					p.Transform(lyricWordPose(word.progress, em, word.glow, center), draw)
				} else {
					draw()
				}
				first = last
			}
		}
	}
	return layout.Width, layout.Height, paint
}
