package main

import (
	"image"
	"image/draw"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func desktopLyricTint(argb uint32, accent s.Color, coverAccent, hasWords bool) s.Color {
	if argb != 0 {
		return s.RGB(uint8(argb>>16), uint8(argb>>8), uint8(argb))
	}
	if coverAccent && accent.IsSet() {
		recoverChannel := func(value uint8) float64 { return max(0, min(1, (float64(value)/255-.78)/.22)) }
		r, g, b := recoverChannel(accent.R), recoverChannel(accent.G), recoverChannel(accent.B)
		peak := max(r, g, b)
		if peak <= .02 {
			return s.RGB(255, 255, 255)
		}
		vivid := func(channel float64) uint8 { return uint8(math.Round(255 * (.18 + .82*channel/peak))) }
		return s.RGB(vivid(r), vivid(g), vivid(b))
	}
	if hasWords {
		return s.RGB(0x7f, 0xd4, 0xff)
	}
	return s.RGB(255, 255, 255)
}

// Android 传入物理像素、字体缩放和原始音节。布局只在线条或样式变化时生成。
type overlaySpec struct {
	Width, Size                int
	Density, Scaled            float32
	Primary, Secondary, Title  string
	Color, Accent              uint32
	Playing, Controls, Editing bool
	Words                      []lyricWord
}
type overlayButton struct {
	X, Y, W, H    int
	Action, Label string
	Value         int64
	Selected      bool
}
type overlayMask struct {
	x0, x1     int
	start, end int64
	rtl        bool
}
type overlayStrip struct {
	normal, lit *image.RGBA
	box         image.Rectangle
	masks       []overlayMask
}
type overlayFrame struct {
	Width, Height int
	Buttons       []overlayButton
	Animated      bool
	base          *image.RGBA
	strips        []overlayStrip
	gap, speed    int
}

func overlayRound(x float32) int { return int(math.Round(float64(x))) }

// 直接使用 MyGo 的字符索引，避免在 Android 和 Go 间传递不同编码的偏移。
type overlaySpan struct {
	start, end int
	from, to   int64
}

func overlaySpans(line string, words []lyricWord) []overlaySpan {
	if len(words) == 0 || line == "" {
		return nil
	}
	var joined strings.Builder
	joined.Grow(len(line))
	for _, word := range words {
		joined.WriteString(word.Text)
	}
	raw := joined.String()
	cursor := 0
	if raw != line {
		if strings.TrimSpace(raw) != line {
			return nil
		}
		cursor = utf8.RuneCountInString(strings.TrimLeftFunc(raw, unicode.IsSpace)) - utf8.RuneCountInString(raw)
	}
	n := utf8.RuneCountInString(line)
	spans := make([]overlaySpan, 0, len(words))
	for _, word := range words {
		start := max(0, cursor)
		cursor += utf8.RuneCountInString(word.Text)
		if end := min(cursor, n); end > start && word.EndTimeMS >= word.StartTimeMS {
			spans = append(spans, overlaySpan{start, end, word.StartTimeMS, word.EndTimeMS})
		}
	}
	return spans
}

// 保留原文的字符索引，连续的回车和换行分别占一个空格。
var overlayLineBreaks = strings.NewReplacer("\n", " ", "\r", " ")

func (f *overlayFrame) addLine(line string, box image.Rectangle, size float32, tint s.Color, words []overlaySpan, shadow bool) {
	if line == "" || box.Empty() {
		return
	}
	line = overlayLineBreaks.Replace(line)
	style := s.Of(s.FontWeight(s.Semibold), s.FontSize(size))
	strip := overlayStrip{box: box}
	height := box.Dy()
	width := 0
	ui.RenderDraw(1, 1, 1, func(p *ui.Painter, _ ui.Rect) {
		layout := p.ShapeText(line, style, 0)
		width = min(int(math.Ceil(float64(layout.Width)))+6, min(32768, 6_000_000/height))
		if len(words) == 0 {
			return
		}
		strip.masks = make([]overlayMask, 0, len(words))
		selection := layout.Selection(0, 0)
		for _, w := range words {
			a, b := w.start, w.end
			x, _, _ := layout.Caret(a)
			y, _, _ := layout.Caret(b)
			selection = layout.AppendSelection(selection[:0], a, b, false)
			for _, rect := range selection {
				lo, hi := overlayRound(rect.X)+3, overlayRound(rect.X+rect.W)+3
				if hi > lo {
					strip.masks = append(strip.masks, overlayMask{lo, hi, w.from, w.to, x > y})
				}
			}
		}
	})
	if width <= 0 {
		return
	}
	paint := func(color s.Color) *image.RGBA {
		return transparentOverlay(width, height, func(p *ui.Painter, r ui.Rect) {
			l := p.ShapeText(line, style, 0)
			y := (r.H - l.Height) / 2
			if shadow {
				p.Text(l, 3, y+2, s.RGBA(0, 0, 0, .55))
				p.Text(l, 2, y, s.RGBA(0, 0, 0, .30))
				p.Text(l, 4, y, s.RGBA(0, 0, 0, .30))
			}
			p.Text(l, 3, y, color)
		})
	}
	if len(strip.masks) > 0 {
		strip.normal = paint(s.RGBA(255, 255, 255, .48))
		strip.lit = paint(tint)
	} else {
		strip.normal = paint(tint)
	}
	f.Animated = f.Animated || width > box.Dx()
	f.strips = append(f.strips, strip)
}

func newOverlayFrame(o overlaySpec) *overlayFrame {
	if o.Width < 1 || o.Width > 8192 || o.Density <= 0 || o.Density > 10 || o.Scaled <= 0 || o.Scaled > 16 {
		return nil
	}
	dp := func(n int) int { return overlayRound(float32(n) * o.Density) }
	size := float32(min(40, max(14, o.Size)))
	h := overlayRound((size + 6) * o.Scaled)
	sub := 0
	if o.Secondary != "" {
		sub = overlayRound((size*.64 + 6) * o.Scaled)
	}
	lyrics := dp(12) + h + sub
	height := lyrics
	if o.Controls {
		height += dp(104)
		if o.Editing {
			height += dp(96)
		}
	}
	if height < 1 || height*o.Width > 12_000_000 {
		return nil
	}
	f := &overlayFrame{Width: o.Width, Height: height, gap: dp(36), speed: max(1, dp(30))}
	f.Buttons = append(f.Buttons, overlayButton{W: o.Width, H: lyrics, Action: "toggle", Label: o.Primary + " " + o.Secondary})
	accent := desktopLyricTint(o.Accent, s.Color{}, false, false)
	tint := func(words bool) s.Color { return desktopLyricTint(o.Color, accent, o.Accent != 0, words) }
	margin := dp(8)
	spans := overlaySpans(o.Primary, o.Words)
	f.addLine(o.Primary, image.Rect(margin, dp(6), o.Width-margin, dp(6)+h), size*o.Scaled, tint(len(spans) > 0), spans, true)
	f.addLine(o.Secondary, image.Rect(margin, dp(6)+h, o.Width-margin, dp(6)+h+sub), size*.64*o.Scaled, tint(false), nil, true)
	f.Animated = f.Animated || o.Playing && len(spans) > 0
	if !o.Controls {
		return f
	}
	f.addLine(o.Title, image.Rect(dp(22), lyrics+dp(4), o.Width-dp(64), lyrics+dp(52)), float32(dp(16)), s.RGB(244, 246, 251), nil, false)
	f.base = transparentOverlay(o.Width, height, func(p *ui.Painter, _ ui.Rect) {
		// 透明图层绘制两遍，命中区域只保留一份。
		f.Buttons = f.Buttons[:1]
		left, right := dp(8), o.Width-dp(8)
		p.Fill(ui.Rect{X: float32(left), Y: float32(lyrics), W: float32(right - left), H: float32(height - lyrics)}, s.RGBA(24, 27, 36, .96), float32(dp(18)))
		normal, active := s.RGB(243, 245, 252), s.RGB(117, 198, 255)
		button := func(x, y, w int, action, label, text string, value int64, selected bool) {
			f.Buttons = append(f.Buttons, overlayButton{x, y, w, dp(48), action, label, value, selected})
			cx, cy := float32(x)+float32(w)/2, float32(y)+float32(dp(24))
			disk := func(radius int, color s.Color) {
				r := float32(dp(radius))
				p.Fill(ui.Rect{X: cx - r, Y: cy - r, W: 2 * r, H: 2 * r}, color, r)
			}
			color := normal
			if selected {
				color = active
			}
			if action == "color" && value != 0 {
				if selected {
					disk(16, active)
					disk(14, s.RGB(24, 27, 36))
				}
				disk(11, desktopLyricTint(uint32(value), s.Color{}, false, false))
				return
			}
			if action == "play" {
				disk(21, active)
				color = s.RGB(18, 30, 47)
			}
			if action == "play" || action == "prev" || action == "next" {
				line := func(x, y, x2, y2 float32) {
					p.Line(cx+x*o.Density, cy+y*o.Density, cx+x2*o.Density, cy+y2*o.Density, 3*o.Density, color)
				}
				if action == "play" && o.Playing {
					line(-4, -8, -4, 8)
					line(4, -8, 4, 8)
					return
				}
				dir := float32(1)
				if action == "prev" {
					dir = -1
				}
				var path ui.Path
				path.MoveTo(cx-6*dir*o.Density, cy-9*o.Density).LineTo(cx+8*dir*o.Density, cy).LineTo(cx-6*dir*o.Density, cy+9*o.Density).Close()
				p.FillPath(&path, color)
				if action != "play" {
					line(dir*10, -8, dir*10, 8)
				}
				return
			}
			font := min(float32(dp(15)), float32(w)/2.4)
			if action == "close" || action == "size" {
				font = float32(dp(23))
			}
			l := p.ShapeText(text, s.Of(s.FontSize(font), s.FontWeight(s.Semibold)), 0)
			p.Text(l, cx-l.Width/2, cy-l.Height/2, color)
		}
		button(right-dp(48), lyrics+dp(4), dp(48), "close", "关闭桌面歌词", "×", 0, false)
		row := func(i, y int) (int, int, int) {
			return left + i*(right-left)/5, lyrics + dp(y), (i+1)*(right-left)/5 - i*(right-left)/5
		}
		for i, a := range []string{"lock", "prev", "play", "next", "style"} {
			x, y, w := row(i, 52)
			label := []string{"锁定歌词并穿透", "上一首", "播放", "下一首", "调整歌词样式"}[i]
			if i == 2 && o.Playing {
				label = "暂停"
			}
			button(x, y, w, a, label, []string{"锁定", "", "", "", "样式"}[i], 0, i == 4 && o.Editing)
		}
		if !o.Editing {
			return
		}
		for i, v := range []uint32{0xff007aff, 0xff00c853, 0xffe53935, 0xffffffff, 0} {
			x, y, w := row(i, 100)
			button(x, y, w, "color", []string{"蓝色", "绿色", "红色", "白色", "跟随自动配色"}[i], "自动", int64(v), v == o.Color)
		}
		for _, i := range []int{0, 4} {
			x, y, w := row(i, 148)
			if i == 0 && size > 14 {
				button(x, y, w, "size", "缩小歌词", "−", int64(max(14, size-2)), false)
			}
			if i == 4 && size < 40 {
				button(x, y, w, "size", "放大歌词", "+", int64(min(40, size+2)), false)
			}
		}
		l := p.ShapeText("字号  "+strconv.Itoa(int(size)), s.FontSize(float32(dp(15))), 0)
		p.Text(l, (float32(o.Width)-l.Width)/2, float32(lyrics+dp(172))-l.Height/2, normal)
	})
	return f
}

// 逐帧只复制可见区域，文字排版、阴影和按键不跟随播放进度重绘。
func (f *overlayFrame) draw(dst *image.RGBA, position, elapsed int64) {
	if f.base != nil {
		draw.Draw(dst, dst.Bounds(), f.base, image.Point{}, draw.Src)
	} else {
		clear(dst.Pix)
	}
	for _, strip := range f.strips {
		width := strip.normal.Bounds().Dx()
		x := strip.box.Min.X + (strip.box.Dx()-width)/2
		repeat := 0
		if width > strip.box.Dx() {
			repeat = width + f.gap
			duration := int64(repeat) * 1000 / int64(f.speed)
			offset := max(int64(0), elapsed%(duration+1200)-1200) * int64(f.speed) / 1000
			x = strip.box.Min.X - int(offset)
		}
		for x < strip.box.Max.X {
			origin := image.Pt(x, strip.box.Min.Y)
			visible := strip.normal.Bounds().Add(origin).Intersect(strip.box)
			op := draw.Src
			if f.base != nil && strip.box.Min.Y >= f.Buttons[0].H {
				op = draw.Over
			}
			strip.drawVisible(dst, visible, origin, position, op)
			if repeat == 0 {
				break
			}
			x += repeat
		}
	}
}

// 合并相邻的高亮区，只在间隙绘制普通底图。双向文字的高亮区可能乱序，
// 游标只向右移动，避免普通底图覆盖已经画好的高亮。
func (strip *overlayStrip) drawVisible(dst *image.RGBA, visible image.Rectangle, origin image.Point, position int64, op draw.Op) {
	if visible.Empty() {
		return
	}
	cursor := visible.Min.X
	drawNormal := func(end int) {
		if end > cursor {
			r := visible
			r.Min.X, r.Max.X = cursor, end
			draw.Draw(dst, r, strip.normal, r.Min.Sub(origin), op)
			cursor = end
		}
	}
	var pending image.Rectangle
	flush := func() {
		if pending.Empty() {
			return
		}
		drawNormal(pending.Min.X)
		draw.Draw(dst, pending, strip.lit, pending.Min.Sub(origin), draw.Src)
		cursor = max(cursor, pending.Max.X)
	}
	for _, mask := range strip.masks {
		if position < mask.start {
			continue
		}
		a, b := mask.x0, mask.x1
		if position < mask.end {
			filled := int(float64(b-a) * float64(position-mask.start) / float64(mask.end-mask.start))
			if mask.rtl {
				a = b - filled
			} else {
				b = a + filled
			}
		}
		r := image.Rect(origin.X+a, visible.Min.Y, origin.X+b, visible.Max.Y).Intersect(visible)
		if r.Empty() {
			continue
		}
		if !pending.Empty() && r.Min.X <= pending.Max.X && r.Max.X >= pending.Min.X {
			pending = pending.Union(r)
		} else {
			flush()
			pending = r
		}
	}
	flush()
	drawNormal(visible.Max.X)
}

// RenderDraw 使用不透明的窗口底色。分别以黑白为底绘制同一静态图层，
// 由两次合成的通道差恢复覆盖率，输出 Android 位图要求的预乘透明度。
func transparentOverlay(w, h int, paint func(*ui.Painter, ui.Rect)) *image.RGBA {
	render := func(v uint8) *image.RGBA {
		return ui.RenderDraw(w, h, 1, func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, s.RGB(v, v, v), 0)
			paint(p, r)
		})
	}
	black, white := render(0), render(255)
	for i := 0; i < len(black.Pix); i += 4 {
		b, a := black.Pix[i:i+4], white.Pix[i:i+4]
		diff := int(a[0]) + int(a[1]) + int(a[2]) - int(b[0]) - int(b[1]) - int(b[2])
		b[3] = uint8(max(int(b[0]), int(b[1]), int(b[2]), 255-max(0, (diff+1)/3)))
	}
	return black
}
