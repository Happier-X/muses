package main

import "testing"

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
