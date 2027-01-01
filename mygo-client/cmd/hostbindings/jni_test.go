package main

import (
	"strings"
	"testing"
)

func TestNativeBindings(t *testing.T) {
	sources := jniSources("../..")
	for _, name := range []string{"PlaybackNative", "OverlayNative", "MusesPcm", "MusesCatalog"} {
		if !strings.Contains(sources[name], "external fun ") {
			t.Errorf("缺少原生绑定 %s", name)
		}
	}
	if !strings.Contains(sources["PlaybackNative"], "focusSize(width: Int, height: Int): Long") || !strings.Contains(sources["OverlayNative"], ": SystemThumbnailDecoder()") {
		t.Fatal("通知或缩略图绑定不匹配")
	}
	if !strings.Contains(sources["OverlayNative"], "open(service: ByteArray, page: ByteArray, notification: Boolean): Long") {
		t.Fatal("歌词快照绑定不匹配")
	}
	for _, signature := range []string{
		"lyricPoll(now: Long, read: Long, cover: Long, changed: Boolean, precise: Boolean, accent: Boolean): Int",
		"restoreConfig(initialOne: Boolean, initialShuffle: Boolean, currentOne: Boolean, currentShuffle: Boolean): Int",
		"notificationPoll(now: Long, last: Long, changed: Boolean, song: Boolean, installed: Boolean, requested: Boolean, sameSong: Boolean, hasLines: Boolean, applied: Boolean, songID: ByteArray): Int",
	} {
		if !strings.Contains(sources["PlaybackNative"], signature) {
			t.Errorf("播放服务缺少绑定 %s", signature)
		}
	}
}
