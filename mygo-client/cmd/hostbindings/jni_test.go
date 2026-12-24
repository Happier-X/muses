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
}
