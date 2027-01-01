package main

import (
	"cmp"
	"math"
	"slices"
	"sort"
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
	offset float32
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

// 合并重叠音节，停顿时沿用上一段的结束时间，回拖时按播放位置重新定位。
func lyricPaintClock(words []lyricWord, position func() int64, active func() bool) *ui.Memo[int64] {
	byStart := func(a, b lyricWord) int { return cmp.Compare(a.StartTimeMS, b.StartTimeMS) }
	if !slices.IsSortedFunc(words, byStart) {
		words = slices.Clone(words)
		slices.SortFunc(words, byStart)
	}
	type gap struct{ from, until int64 }
	var gaps []gap
	start, end := int64(math.MaxInt64), int64(math.MinInt64)
	for i, word := range words {
		if i == 0 {
			start = word.StartTimeMS
		} else if word.StartTimeMS > end {
			gaps = append(gaps, gap{end, word.StartTimeMS})
		}
		end = max(end, word.StartTimeMS, word.EndTimeMS)
	}
	empty := len(words) == 0
	return ui.NewMemo(func() int64 {
		if empty || !active() {
			return 0
		}
		ms := position()
		if ms < start {
			// 零时长音节在起点立即完成，不能把起唱前的时间钳制到起点。
			return math.MinInt64
		}
		if len(gaps) > 0 && ms < end {
			i := sort.Search(len(gaps), func(i int) bool { return ms < gaps[i].until })
			if i < len(gaps) && ms >= gaps[i].from {
				return gaps[i].from
			}
		}
		return min(ms, end)
	})
}

func timedLyricLine(line lyricLine, size float32, align s.Alignment, style s.Attr, motion bool, position func() int64,
	contentColor func() s.Color, active func() bool,
) {
	ctx := ui.Current()
	tint := ui.NewMemo(contentColor)
	playing := ui.NewMemo(active)
	now := lyricPaintClock(line.Syllables, position, playing.Get)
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
			ui.TextShape{Width: key.width, Align: align}, lyricFillOptions{motion: motion})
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

func lyricStaggerProgress(progress float32, index, count int) float32 {
	// 保留旧版的错峰比例，让排在后面的字形在音节结束前也能回到原位。
	delay := .4 * float32(index) / float32(count)
	return min(1, max(0, (progress-delay)/(1-delay)))
}

type lyricStaggeredGlyph struct {
	cluster, line int
	center        ui.Point
	draw          func(*ui.Painter, ui.Rect, s.Color, s.Color)
}

type lyricFillOptions struct {
	motion, singleLine bool
	orderedWords       bool
	unsung             s.Color
	shadow             s.Attr
}

func shapeLyricFill(line lyricLine, style s.Attr, shape ui.TextShape, options lyricFillOptions) (width, height float32, paint lyricFillPainter) {
	type wordRange struct {
		word       *lyricWord
		start, end int
		pieces     []lyricFillPiece
		width      float32
		progress   float32
		glow       float32
		glyphs     []lyricStaggeredGlyph
	}
	expected := min(len(line.Syllables), len(line.Text))
	words := make([]wordRange, 0, expected)
	var display strings.Builder
	if options.singleLine {
		display.Grow(len(line.Text))
	}
	var baseSpans []ui.Span
	var baseStarts []int
	hasShadow := options.shadow != (s.Attr{})
	if hasShadow {
		baseSpans = make([]ui.Span, 0, expected)
		baseStarts = make([]int, 0, expected)
	}
	offset := 0
	previousCR := false
	visit := func(text string, word *lyricWord) {
		if options.singleLine {
			// 跨音节的 CRLF 只占一个空格，由前一个片段的 CR 负责。
			if previousCR {
				text = strings.TrimPrefix(text, "\n")
			}
			previousCR = strings.HasSuffix(text, "\r")
			if text == "" {
				return
			}
			// 先匹配原文，再按实际显示的文本记录字形位置。
			if strings.ContainsAny(text, "\r\n") {
				text = marqueeLineBreaks.Replace(text)
			}
			display.WriteString(text)
		}
		end := offset + utf8.RuneCountInString(text)
		if hasShadow {
			baseSpans = append(baseSpans, ui.Span{Text: text})
			baseStarts = append(baseStarts, offset)
		}
		if word != nil {
			timed := wordRange{word: word, start: offset, end: end}
			if options.motion {
				timed.glow = lyricGlowStrength(*word)
			}
			words = append(words, timed)
		}
		offset = end
	}
	if options.orderedWords && len(line.Syllables) > 0 {
		// 桌面歌词已验证音节按顺序拼成整行。无效时间只影响当前音节。
		for i := range line.Syllables {
			word := &line.Syllables[i]
			if word.Text == "" {
				continue
			}
			if word.EndTimeMS < word.StartTimeMS {
				visit(word.Text, nil)
			} else {
				visit(word.Text, word)
			}
		}
	} else {
		visitLyricFragments(line, visit)
	}
	text := line.Text
	if options.singleLine {
		text = display.String()
	}
	layout := ui.ShapeRichTextWith([]ui.Span{{Text: text}}, style, shape)
	wordAt := make([]*wordRange, offset)
	for i := range words {
		word := &words[i]
		for runeIndex := word.start; runeIndex < word.end; runeIndex++ {
			wordAt[runeIndex] = word
		}
	}

	// 通常一个音节只有一个选区。整行共用底层数组，跨行音节可占多个连续选区。
	pieces := make([]lyricFillPiece, 0, len(words))
	// 选区只在当前排版中临时使用，绘制时只保留复制后的矩形和中心点。
	selection := layout.Selection(0, 0)
	for i := range words {
		word := &words[i]
		first := len(pieces)
		selection = layout.AppendSelection(selection[:0], word.start, word.end, false)
		for _, rect := range selection {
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
				pieces = append(pieces, lyricFillPiece{
					bounds: ui.Rect{X: rect.X, Y: rect.Y, W: rect.W, H: rect.H},
					rtl:    rtl, line: index, offset: word.width,
				})
				word.width += rect.W
				break
			}
		}
		word.pieces = pieces[first:len(pieces):len(pieces)]
	}
	em := layout.Params.Style.FontSize()
	if options.motion {
		for index, visual := range layout.Lines {
			for first := 0; first < len(visual.Glyphs); {
				glyph := visual.Glyphs[first]
				last := first + 1
				for last < len(visual.Glyphs) && visual.Glyphs[last].Cluster == glyph.Cluster {
					last++
				}
				start := first
				first = last
				if glyph.Cluster < 0 || glyph.Cluster >= len(wordAt) || glyph.Cluster >= len(layout.Runes) ||
					unicode.IsSpace(layout.Runes[glyph.Cluster]) {
					continue
				}
				word := wordAt[glyph.Cluster]
				if word == nil || word.glow == 0 || len(word.pieces) == 0 {
					continue
				}
				// 连字和组合字符继续使用完整的排版字形簇。
				part := *layout
				part.Lines = slices.Clone(layout.Lines[index : index+1])
				part.Lines[0].Glyphs = visual.Glyphs[start:last]
				center := ui.Point{X: glyph.X + glyph.Advance/2, Y: visual.Y + visual.Height/2}
				selection = layout.AppendSelection(selection[:0], glyph.Cluster, glyph.Cluster+max(1, glyph.Runes), false)
				for _, rect := range selection {
					if rect.Y == visual.Y {
						center.X = rect.X + rect.W/2
						break
					}
				}
				word.glyphs = append(word.glyphs, lyricStaggeredGlyph{
					cluster: glyph.Cluster, line: index, center: center,
					draw: func(p *ui.Painter, bounds ui.Rect, color, glow s.Color) {
						if glow.A == 0 {
							p.Text(&part, bounds.X, bounds.Y, color)
						} else {
							shadow := ui.TextShadow(0, 0, em*word.glow*.3, glow)
							p.TextSpans(&part, []ui.Span{{Text: line.Text, Style: shadow}}, bounds.X, bounds.Y, color)
						}
					},
				})
			}
		}
		for i := range words {
			slices.SortFunc(words[i].glyphs, func(a, b lyricStaggeredGlyph) int {
				return cmp.Compare(a.cluster, b.cluster)
			})
		}
	}
	paint = func(p *ui.Painter, bounds ui.Rect, tint s.Color, active bool, ms int64) {
		bright := p.Theme().Resolve(tint)
		dim := bright.Alpha(.60)
		if options.unsung.IsSet() {
			dim = bright
			if len(words) > 0 {
				dim = p.Theme().Resolve(options.unsung)
			}
		}
		if !active {
			p.Text(layout, bounds.X, bounds.Y, dim)
			return
		}
		reduced := p.Preferences().ReduceMotion
		for i := range words {
			words[i].progress = words[i].word.Progress(ms)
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
				if options.motion && word.progress > 0 && len(word.pieces) > 0 {
					return s.Transparent, true
				}
			}
			return dim, false
		}
		if hasShadow {
			for i := range baseSpans {
				color, _ := colorAt(baseStarts[i])
				baseSpans[i].Style = s.Of(s.TextColor(color), options.shadow)
			}
			p.TextSpans(layout, baseSpans, bounds.X, bounds.Y, dim)
		} else {
			p.TextColored(layout, bounds.X, bounds.Y, dim, colorAt)
		}
		if reduced || len(words) == 0 {
			return
		}
		// 叠加到暗色字形后，亮部应与唱完的词具有相同的透明度。
		overlay := bright
		if bright.A > 0 && dim.A < 255 {
			alpha := max(0, float32(bright.A)-float32(dim.A)) / (255 - float32(dim.A))
			overlay = bright.Alpha(alpha * 255 / float32(bright.A))
		}
		for i := range words {
			word := &words[i]
			if word.progress <= 0 || word.progress >= 1 || len(word.pieces) == 0 {
				continue
			}
			fade := min(word.width, word.pieces[0].bounds.H*.5)
			bands := lyricFillBands(word.width, fade, word.progress)
			if len(word.glyphs) > 0 {
				for index, glyph := range word.glyphs {
					progress := lyricStaggerProgress(word.progress, index, len(word.glyphs))
					center := ui.Point{X: bounds.X + glyph.center.X, Y: bounds.Y + glyph.center.Y}
					glow := bright.Alpha(word.glow * lyricGlowOpacity(progress))
					pose := lyricWordPose(progress, em, word.glow, center)
					p.Transform(pose, func() {
						glyph.draw(p, bounds, dim, glow)
					})
					for _, piece := range word.pieces {
						if piece.line != glyph.line {
							continue
						}
						for _, band := range bands {
							clip := piece.clip(bounds, band.start-piece.offset, band.end-piece.offset)
							if clip.Empty() {
								continue
							}
							// 高亮前沿属于音节，上浮的字形经过同一条前沿。
							clip.Y -= em * .15
							clip.H += em * .3
							p.Clip(clip, 0, func() {
								p.Transform(pose, func() {
									glyph.draw(p, bounds, overlay.Alpha(band.opacity), s.Transparent)
								})
							})
						}
					}
				}
				continue
			}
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
					if options.motion {
						drawWord(dim)
					}
					for _, part := range word.pieces[first:last] {
						for _, band := range bands {
							clip := part.clip(bounds, band.start-part.offset, band.end-part.offset)
							if !clip.Empty() {
								p.Clip(clip, 0, func() { drawWord(overlay.Alpha(band.opacity)) })
							}
						}
					}
				}
				if options.motion {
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
