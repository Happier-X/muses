package main

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDesktopLyricSelectionPausesWhenHidden(t *testing.T) {
	const text = "一二三四五六七八九十"
	line := lyricLine{Text: text, Syllables: []lyricWord{{Text: text, EndTimeMS: 5000}}}
	position := ui.NewSignal[int64](100)
	var last int64
	tt := ui.NewTester(func() {
		desktopLyricMarquee(line, func() float32 { return 24 }, s.Attr{},
			func() s.Color { return s.RGB(255, 255, 255) }, func() int64 {
				last = position.Get()
				return last
			})
	}, 100, 64)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	tt.Advance(1500 * time.Millisecond)
	tt.SetWindowHidden(true)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	before := tt.Stats().Painted
	position.Set(4000)
	tt.Advance(100 * time.Millisecond)
	if last == 4000 || tt.Stats().Painted != before {
		t.Errorf("桌面歌词隐藏后仍读取进度或重绘，进度 %d，绘制节点 %d", last, tt.Stats().Painted-before)
	}
	tt.SetWindowHidden(false)
	tt.Frame()
	if last != 4000 {
		t.Fatal("恢复后没有同步逐字高亮进度", last)
	}
	start := bytes.Clone(tt.Image().Pix)
	tt.Advance(200 * time.Millisecond)
	if bytes.Equal(start, tt.Image().Pix) {
		t.Fatal("恢复后长行没有继续滚动")
	}
}

func TestDesktopLyricSelectionScrollsAfterSyllables(t *testing.T) {
	const text = "一二三四五六七八九十"
	line := lyricLine{Text: text, Syllables: []lyricWord{{Text: text, StartTimeMS: 100, EndTimeMS: 500}}}
	tt := ui.NewTester(func() {
		desktopLyricMarquee(line, func() float32 { return 24 }, s.Attr{},
			func() s.Color { return s.RGB(255, 255, 255) }, func() int64 { return 800 })
	}, 100, 64)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	start := bytes.Clone(tt.Image().Pix)
	tt.Advance(1700 * time.Millisecond)
	if bytes.Equal(start, tt.Image().Pix) {
		t.Fatal("逐字高亮结束后超宽歌词仍应横向滚动")
	}
}

func TestDesktopLyricSelectionRepaintsDuringSyllables(t *testing.T) {
	position := ui.NewSignal[int64](0)
	line := lyricLine{Text: "星", Syllables: []lyricWord{{Text: "星", StartTimeMS: 500, EndTimeMS: 1500}}}
	tt := ui.NewTester(func() {
		desktopLyricMarquee(line, func() float32 { return 24 }, s.Attr{},
			func() s.Color { return s.RGB(255, 255, 255) }, position.Get)
	}, 320, 64)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	check := func(ms int64, expectPaint bool) {
		t.Helper()
		before := tt.Stats().Painted
		position.Set(ms)
		tt.Frame()
		if painted := tt.Stats().Painted - before; (painted > 0) != expectPaint {
			t.Fatalf("播放位置 %d 毫秒，绘制节点数 %d，期望重绘 %v", ms, painted, expectPaint)
		}
	}
	check(300, false)
	check(750, true)
	check(1200, true)
	check(1500, true)
	check(1800, false)
	check(900, true)
	check(200, true)
	check(100, false)
}

func TestDesktopLyricSelectionTranslationKeepsScroll(t *testing.T) {
	prefs := ui.NewSignalFunc(playbackSettings{}, nil)
	v := &screen{preferences: prefs, player: ui.NewSignalFunc(state{SongID: "a"}, nil)}
	lines := []lyricLine{{Text: "一二三四五六七八九十", Translation: "译文"}}
	tt := ui.NewTester(func() {
		v.desktopLyricLines("a", lines, func(string) trackArtwork { return trackArtwork{} },
			func() ui.Preferences { return ui.Preferences{HighContrast: true} })
	}, 120, 88)
	defer checkAndCloseUI(t, tt)
	primary := func() []byte {
		img := tt.Image()
		return bytes.Clone(img.Pix[:img.Stride*30])
	}
	tt.Frame()
	start := primary()
	tt.Advance(1800 * time.Millisecond)
	scrolled := primary()
	if bytes.Equal(start, scrolled) {
		t.Fatal("主歌词未开始滚动")
	}
	for _, enabled := range []bool{true, false} {
		prefs.Set(playbackSettings{Translation: enabled})
		tt.Frame()
		if _, ok := tt.Find("译文"); ok != enabled {
			t.Fatal("译文显示状态不正确", enabled)
		}
		after := primary()
		if bytes.Equal(start, after) {
			t.Fatal("切换译文不应重置主歌词滚动位置", enabled)
		}
		// 新建的滚动行会先静止 1.2 秒，保留的行应继续移动。
		tt.Advance(150 * time.Millisecond)
		if bytes.Equal(after, primary()) {
			t.Fatal("切换译文后主歌词停止滚动", enabled)
		}
	}
}

func TestDesktopLyricSelectionRepeatedTranslation(t *testing.T) {
	player := ui.NewSignalFunc(state{SongID: "a"}, nil)
	v := &screen{player: player, preferences: ui.NewSignalFunc(playbackSettings{Translation: true}, nil)}
	const translation = "这是一句需要滚动才能看完的重复译文"
	lines := []lyricLine{
		{MS: 0, Text: "副歌", Translation: translation},
		{MS: 3000, Text: "副歌", Translation: translation},
	}
	tt := ui.NewTester(func() {
		v.desktopLyricLines("a", lines, func(string) trackArtwork { return trackArtwork{} },
			func() ui.Preferences { return ui.Preferences{HighContrast: true} })
	}, 120, 88)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	start := bytes.Clone(tt.Image().Pix)
	for _, ms := range []int64{3000, 0} {
		tt.Advance(1800 * time.Millisecond)
		if bytes.Equal(start, tt.Image().Pix) {
			t.Fatal("长译文未开始滚动")
		}
		player.Set(state{SongID: "a", PositionMs: ms})
		tt.Frame()
		if !bytes.Equal(start, tt.Image().Pix) {
			t.Fatalf("跳转到 %d 毫秒时，重复译文应从头显示", ms)
		}
	}
}

func TestDesktopLyricSelectionTracksLineChanges(t *testing.T) {
	lines := []lyricLine{{MS: 100, Text: "首行", Translation: "译文"}, {MS: 2000, Text: " "}}
	position := ui.NewSignal[int64](0)
	title := ui.NewSignal("歌名")
	translation := ui.NewSignal(true)
	trackReads, translationReads := 0, 0
	var displayed desktopLyricLine
	tt := ui.NewTester(func() {
		line := desktopLyricSelection(lines, position.Get, func() song {
			trackReads++
			return song{Title: title.Get(), Artist: "歌手"}
		}, func() bool {
			translationReads++
			return translation.Get()
		})
		ui.Watch(line, func(next, _ desktopLyricLine) { displayed = next })
	}, 320, 200)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	if displayed.primary != "歌名" || displayed.secondary != "歌手" {
		t.Fatal(displayed)
	}
	position.Set(100)
	tt.Frame()
	if displayed.line != &lines[0] || displayed.secondary != "译文" {
		t.Fatal(displayed)
	}
	beforeTrack, beforeTranslation := trackReads, translationReads
	title.Set("新歌名")
	for i := int64(1); i <= 100; i++ {
		position.Set(100 + i*16)
		tt.Frame()
	}
	if trackReads != beforeTrack || translationReads != beforeTranslation {
		t.Fatal("行内进度变化重复读取曲目信息或翻译设置")
	}
	translation.Set(false)
	tt.Frame()
	if displayed.secondary != "" {
		t.Fatal("关闭翻译后仍显示译文")
	}
	position.Set(2000)
	tt.Frame()
	if displayed.primary != "新歌名" {
		t.Fatal("空白歌词没有使用最新歌名")
	}
	position.Set(150)
	tt.Frame()
	if displayed.primary != "首行" {
		t.Fatal("回退后未恢复歌词")
	}
}

func TestDesktopLyricsReopenAtDraggedPosition(t *testing.T) {
	area := mygo.Rectangle{X: -1280, Width: 1280, Height: 800}
	var anchor desktopLyricAnchor
	adjusted := anchor.place(700, 240, 0, 800)
	previous := mygo.Point{X: -800, Y: anchor.preferredY(adjusted)}
	width, got := desktopLyricPlacement(area, 68, &previous)
	if width != 600 || got != (mygo.Point{X: -800, Y: 700}) {
		t.Fatalf("重新开启应恢复拖动位置，实际宽度 %d，位置 %+v", width, got)
	}
	_, got = desktopLyricPlacement(mygo.Rectangle{Width: 1000, Height: 600}, 68, &previous)
	if got != (mygo.Point{X: 0, Y: 532}) {
		t.Fatalf("显示器变化后歌词应留在工作区内，实际位置 %+v", got)
	}
}

func BenchmarkDesktopTimedLyric(b *testing.B) {
	line := lyricLine{Text: strings.Repeat("星", 80), Syllables: make([]lyricWord, 80)}
	for i := range line.Syllables {
		line.Syllables[i] = lyricWord{Text: "星", StartTimeMS: int64(i * 100), EndTimeMS: int64((i + 1) * 100)}
	}
	b.ReportAllocs()
	for b.Loop() {
		if len(desktopTimedLyric(line).Syllables) != 80 {
			b.Fatal("音节丢失")
		}
	}
}

func TestDesktopTimedLyricExactMatch(t *testing.T) {
	line := lyricLine{Text: " 星🎵 ", Syllables: []lyricWord{
		{Text: " 星", StartTimeMS: 1, EndTimeMS: 0},
		{Text: ""},
		{Text: "🎵 ", StartTimeMS: 2, EndTimeMS: 3},
	}}
	if got := desktopTimedLyric(line); !reflect.DeepEqual(got, line) {
		t.Fatal("原文完全匹配时应保留首尾空格和原始音节", got)
	}
	line.Syllables[2].EndTimeMS = 1
	if got := desktopTimedLyric(line); len(got.Syllables) != 0 {
		t.Fatal("空音节不能让无效时间的歌词启用逐字高亮")
	}
	line.Syllables[2].EndTimeMS = 3
	line.Text = " 星🎶 "
	if got := desktopTimedLyric(line); len(got.Syllables) != 0 {
		t.Fatal("等长但内容不同的音节不应启用逐字高亮")
	}
}

func TestDesktopTimedLyricRequiresMatchingTextAndValidTimes(t *testing.T) {
	line := lyricLine{Text: "你好", Syllables: []lyricWord{
		{Text: "  你", StartTimeMS: 100, EndTimeMS: 200},
		{Text: "好　", StartTimeMS: 200, EndTimeMS: 200},
	}}
	want := []lyricWord{{Text: "你", StartTimeMS: 100, EndTimeMS: 200}, {Text: "好", StartTimeMS: 200, EndTimeMS: 200}}
	if got := desktopTimedLyric(line); !reflect.DeepEqual(got.Syllables, want) || line.Syllables[0].Text != "  你" {
		t.Fatalf("应裁掉首尾空白并保留合法音节时序，实际为 %+v", got.Syllables)
	}
	line.Text = "你好啊"
	if got := desktopTimedLyric(line); len(got.Syllables) != 0 || got.Text != "你好啊" {
		t.Fatal("音节与原文不匹配时应保留原文并关闭逐字高亮")
	}
	line.Text = "你好"
	line.Syllables[0].EndTimeMS, line.Syllables[1].EndTimeMS = 50, 150
	if got := desktopTimedLyric(line); len(got.Syllables) != 0 {
		t.Fatal("所有音节都为负时长时应按普通歌词显示")
	}
}

func TestDesktopLyricsRequireCurrentSnapshot(t *testing.T) {
	key := desktopLyricRequest{songID: "曲目甲", revision: 3}
	snapshot := &desktopLyricSnapshot{request: key}
	if !snapshot.matches(key) || snapshot.matches(desktopLyricRequest{}) ||
		snapshot.matches(desktopLyricRequest{songID: "曲目乙", revision: 3}) ||
		snapshot.matches(desktopLyricRequest{songID: "曲目甲", revision: 4}) ||
		(*desktopLyricSnapshot)(nil).matches(key) {
		t.Fatal("只有当前曲目及其当前歌词版本对应的快照才应显示")
	}
}

func TestDesktopLyricsRestorePositionAfterClosingStyle(t *testing.T) {
	const top, bottom = 0, 800
	var anchor desktopLyricAnchor
	controls := desktopLyricHeight(lyricWindowState{panel: desktopLyricControls, font: 22})
	style := desktopLyricHeight(lyricWindowState{panel: desktopLyricStyle, font: 22})
	original := bottom - controls
	expanded := anchor.place(original, style, top, bottom)
	if style <= controls || expanded != bottom-style {
		t.Fatalf("样式面板展开后应避开屏幕底边：高度 %d，位置 %d", style, expanded)
	}
	if restored := anchor.place(expanded, controls, top, bottom); restored != original {
		t.Fatalf("收起后应恢复控制面板的位置：位置 %d，预期 %d", restored, original)
	}
}

func TestDesktopLyricsKeepNewlyDraggedPosition(t *testing.T) {
	const top, bottom = 0, 800
	var anchor desktopLyricAnchor
	anchor.place(650, 250, top, bottom)
	if restored := anchor.place(400, 150, top, bottom); restored != 400 {
		t.Fatalf("拖动后应保留新位置：%d", restored)
	}
}

func TestDesktopLyricTintRespectsCoverAccent(t *testing.T) {
	accent := s.RGB(220, 200, 240)
	white := s.RGB(255, 255, 255)
	wordColor := s.RGB(0x7f, 0xd4, 0xff)
	if got := desktopLyricTint(0, accent, false, true); got != wordColor {
		t.Fatalf("关闭封面强调色时，逐字歌词应使用默认蓝色：%v", got)
	}
	if got := desktopLyricTint(0, accent, false, false); got != white {
		t.Fatalf("关闭封面强调色时，普通歌词应使用白色：%v", got)
	}
	if got := desktopLyricTint(0, s.Color{}, true, true); got != wordColor {
		t.Fatalf("封面没有强调色时，逐字歌词应回退默认蓝色：%v", got)
	}
	if got := desktopLyricTint(0, accent, true, true); got == white || got == wordColor {
		t.Fatalf("开启封面强调色时应使用还原后的封面色：%v", got)
	}
	if got := desktopLyricTint(0xff00c853, accent, false, false); got != s.RGB(0, 0xc8, 0x53) {
		t.Fatalf("手动颜色应优先于封面强调色：%v", got)
	}
}
