package main

import (
	"bytes"
	"image"
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
)

func BenchmarkOverlayWordProgress(b *testing.B) {
	box := image.Rect(0, 0, 1080, 84)
	strip := overlayStrip{box: box, normal: image.NewRGBA(box), lit: image.NewRGBA(box)}
	for i := range 24 {
		start := int64(i * 200)
		strip.masks = append(strip.masks, overlayMask{i * 45, (i + 1) * 45, start, start + 200, false})
	}
	f := overlayFrame{strips: []overlayStrip{strip}}
	dst := image.NewRGBA(box)
	b.ReportAllocs()
	for b.Loop() {
		f.draw(dst, 3700, 0)
	}
}

func TestOverlayMixedDirections(t *testing.T) {
	box := image.Rect(0, 0, 12, 1)
	strip := overlayStrip{box: box, normal: image.NewRGBA(box), lit: image.NewRGBA(box),
		masks: []overlayMask{
			{8, 12, 0, 200, true},
			{1, 3, 0, 0, false},
			{3, 5, 0, 0, false},
			{4, 6, 0, 0, false},
		},
	}
	for x := range box.Dx() {
		strip.normal.Pix[x*4+3] = 1
		strip.lit.Pix[x*4+3] = 2
	}
	f := overlayFrame{strips: []overlayStrip{strip}}
	dst := image.NewRGBA(box)
	for _, tc := range []struct {
		pos  int64
		want string
	}{
		{200, "122222112222"}, {100, "122222111122"}, {0, "122222111111"},
	} {
		f.draw(dst, tc.pos, 0)
		for x := range box.Dx() {
			if got := dst.RGBAAt(x, 0).A; got != tc.want[x]-'0' {
				t.Fatalf("进度 %d 毫秒，第 %d 列透明度错误 %d", tc.pos, x, got)
			}
		}
	}
}

func TestOverlayLineBreakMasks(t *testing.T) {
	box := image.Rect(0, 0, 360, 48)
	masks := func(line string) []overlayMask {
		var f overlayFrame
		f.addLine(line, box, 20, s.RGB(255, 255, 255),
			[]overlaySpan{{0, 1, 0, 100}, {3, 5, 100, 200}, {5, 6, 200, 300}}, false)
		return f.strips[0].masks
	}
	got, want := masks("A\r\nBC星"), masks("A  BC星")
	if len(want) != 3 || !slices.Equal(got, want) {
		t.Fatalf("换行后逐字高亮位置发生偏移，得到 %v，预期 %v", got, want)
	}
}

func TestOverlayProgress(t *testing.T) {
	words := []lyricWord{{Text: "  你 ", StartTimeMS: 1000, EndTimeMS: 2000}, {Text: "好！ ", StartTimeMS: 2500, EndTimeMS: 3500}}
	if !slices.Equal(overlaySpans("你 好！", words), []overlaySpan{{0, 2, 1000, 2000}, {2, 4, 2500, 3500}}) || len(overlaySpans("别的歌词", words)) != 0 {
		t.Fatal("字符裁剪或内容检查错误")
	}
	words = []lyricWord{{Text: "A🎵", StartTimeMS: 1000, EndTimeMS: 1000}, {Text: "BC", StartTimeMS: 2500, EndTimeMS: 1500}}
	if !slices.Equal(overlaySpans("A🎵BC", words), []overlaySpan{{0, 2, 1000, 1000}}) {
		t.Fatal("表情或异常时间范围处理错误")
	}
	o := overlaySpec{Width: 360, Size: 22, Density: 1, Scaled: 1, Primary: "A🎵BC", Secondary: "Translation", Playing: true, Words: []lyricWord{{Text: "A🎵", StartTimeMS: 0, EndTimeMS: 1000}, {Text: "BC", StartTimeMS: 1200, EndTimeMS: 2000}}}
	f := newOverlayFrame(o)
	if !f.Animated || len(f.strips) != 2 || len(f.strips[0].masks) < 2 || f.Height != 60 {
		t.Fatalf("布局异常 %d %d", len(f.strips), f.Height)
	}
	pixels := func(pos int64) []byte {
		img := image.NewRGBA(image.Rect(0, 0, f.Width, f.Height))
		f.draw(img, pos, 0)
		if img.Pix[3] != 0 {
			t.Fatal("悬浮层背景不透明")
		}
		return img.Pix
	}
	start, middle, end := pixels(0), pixels(500), pixels(2000)
	if !bytes.Equal(pixels(1000), pixels(1150)) {
		t.Fatal("间隙中不应继续高亮")
	}
	if bytes.Equal(start, middle) || bytes.Equal(middle, end) || !bytes.Equal(start, pixels(0)) {
		t.Fatal("逐字高亮或回退错误")
	}
	if !bytes.Equal(start[len(start)-360*4*20:], end[len(end)-360*4*20:]) {
		t.Fatal("翻译受到逐字高亮影响")
	}
}

func TestOverlayControls(t *testing.T) {
	o := overlaySpec{Width: 720, Density: 2, Scaled: 2, Size: 22, Title: "Test", Primary: "One", Controls: true, Editing: true, Color: 0xff007aff}
	f := newOverlayFrame(o)
	if f == nil || len(f.Buttons) != 14 || f.Animated {
		t.Fatalf("操作区域错误 %d", len(f.Buttons))
	}
	img := image.NewRGBA(f.base.Bounds())
	f.draw(img, 0, 0)
	if img.RGBAAt(0, 0).A != 0 || img.RGBAAt(f.Width/2, 10).A != 0 {
		t.Fatal("控制面板遮挡了歌词透明区域")
	}
	if c := img.RGBAAt(f.Width/2-42, f.Buttons[0].H+10); c.A < 200 || c.R > 50 {
		t.Fatal("标题背景覆盖了面板", c)
	}
	hits := map[string]int{}
	for i, b := range f.Buttons {
		if b.Label == "" || b.Action == "" || b.X < 0 || b.Y < 0 || b.X+b.W > f.Width || b.Y+b.H > f.Height {
			t.Fatal(b)
		}
		for _, other := range f.Buttons[:i] {
			if image.Rect(b.X, b.Y, b.X+b.W, b.Y+b.H).Overlaps(image.Rect(other.X, other.Y, other.X+other.W, other.Y+other.H)) {
				t.Fatal(b, other)
			}
		}
		if b.Action == "color" && b.Selected != (b.Value == int64(o.Color)) {
			t.Fatal(b)
		}
		hits[b.Action]++
	}
	if hits["color"] != 5 || hits["size"] != 2 || hits["lock"] != 1 || hits["play"] != 1 {
		t.Fatal(hits)
	}
	for _, size := range []int{14, 40} {
		o.Size = size
		for _, b := range newOverlayFrame(o).Buttons {
			if b.Action == "size" && (b.Value < 14 || b.Value > 40) {
				t.Fatal(b)
			}
		}
	}
}

func TestOverlayMarquee(t *testing.T) {
	f := newOverlayFrame(overlaySpec{Width: 240, Density: 1, Scaled: 1, Size: 22, Primary: "Long scrolling text that exceeds the viewport"})
	if f == nil || !f.Animated {
		t.Fatal("长句未启用滚动")
	}
	a, b := image.NewRGBA(image.Rect(0, 0, f.Width, f.Height)), image.NewRGBA(image.Rect(0, 0, f.Width, f.Height))
	f.draw(a, 0, 0)
	f.draw(b, 0, 1000)
	if !bytes.Equal(a.Pix, b.Pix) {
		t.Fatal("提前开始滚动")
	}
	f.draw(b, 0, 2300)
	if bytes.Equal(a.Pix, b.Pix) {
		t.Fatal("长句没有滚动")
	}
	if newOverlayFrame(overlaySpec{}) != nil {
		t.Fatal("空布局应被拒绝")
	}
}
