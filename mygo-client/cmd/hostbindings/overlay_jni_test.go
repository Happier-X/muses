package main

import (
	"strings"
	"testing"
)

func TestOverlayLayoutBindings(t *testing.T) {
	source := jniSources("../..")["OverlayNative"]
	for _, signature := range []string{
		"update(id: Long, position: Long, now: Long, playing: Boolean, translation: Boolean, installed: Int, screen: Int, density: Float, scaled: Float, size: Int, color: Long, accent: Int, controls: Boolean, editing: Boolean): Long",
		"prepare(session: Long, revision: Long): ByteArray",
		"lineIndex(id: Long, position: Long): Int",
		"lineText(id: Long, index: Int): ByteArray",
	} {
		if !strings.Contains(source, signature) {
			t.Errorf("悬浮歌词排版绑定不匹配 %s", signature)
		}
	}
}
