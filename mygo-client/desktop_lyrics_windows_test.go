package main

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
)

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
