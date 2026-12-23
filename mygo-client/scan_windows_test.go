package main

import "testing"

func TestSupportedAudioExtensions(t *testing.T) {
	for _, name := range []string{"a.flac", "b.MP3", "c.m4b", "d.opus"} {
		if !supportedAudio(name) { t.Fatalf("应支持 %s", name) }
	}
	for _, name := range []string{"cover.jpg", "playlist.m3u", "readme.txt"} {
		if supportedAudio(name) { t.Fatalf("不应支持 %s", name) }
	}
}

func TestProbeQuality(t *testing.T) {
	if got := (probeStream{CodecName: "flac", SampleRate: "96000", Bits: 24}).quality(); got != "Hi-Res" { t.Fatal(got) }
	if got := (probeStream{CodecName: "flac", SampleRate: "44100", Bits: 16}).quality(); got != "SQ" { t.Fatal(got) }
	if got := (probeStream{CodecName: "mp3", BitRate: "320000"}).quality(); got != "HQ" { t.Fatal(got) }
	if got := (probeStream{CodecName: "mp3", BitRate: "128000"}).quality(); got != "标准" { t.Fatal(got) }
}
