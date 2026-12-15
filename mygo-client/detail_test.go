package main

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestLyrics(t *testing.T) {
	lines := parseLyrics("\ufeff[ar:人]\r\n[offset:+100]\n[00:02.345][00:01.2]风\n[00:01.20]Wind\n[00:03]<00:03.00>雨")
	want := []lyricLine{{1100, "风\nWind"}, {2245, "风"}, {2900, "雨"}}
	if !slices.Equal(lines, want) {
		t.Fatal(lines)
	}
	for _, tc := range []struct {
		ms    int64
		index int
	}{{0, -1}, {1100, 0}, {2244, 0}, {2245, 1}, {10000, 2}, {1200, 0}} {
		if n := activeLine(lines, tc.ms); n != tc.index {
			t.Fatalf("%d ms: %d", tc.ms, n)
		}
	}
	if got := parseLyrics("[250,500](250,250,0)好(500,250)啊"); len(got) != 1 || got[0] != (lyricLine{250, "好啊"}) {
		t.Fatal(got)
	}
	plain := parseLyrics("首行\r\n次行")
	if len(plain) != 2 || activeLine(plain, 3000) != -1 || len(parseLyrics("[ti:空]\n  ")) != 0 {
		t.Fatal(plain)
	}
}

func waitText(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
		tt.Frame()
		if tt.HasExactText(text) {
			return
		}
		time.Sleep(time.Millisecond * 5)
	}
	t.Fatalf("未显示 %q: %q", text, tt.Texts())
}

func TestTrackChangeDropsLateReply(t *testing.T) {
	id := ui.NewSignal("first")
	started := make(chan context.Context, 1)
	release := make(chan struct{})
	finished := make(chan struct{})
	fetch := func(ctx context.Context, key string) (string, error) {
		if key == "first" {
			started <- ctx
			<-release
			close(finished)
		}
		return key, nil
	}
	tt := ui.NewTester(func() {
		ui.DynamicOn(id.Get, func(key string) {
			trackPart(key, fetch, func(value string) { ui.Text(value) })
		})
	}, 320, 420)
	defer tt.Close()
	var old context.Context
	select {
	case old = <-started:
	case <-time.After(time.Second):
		t.Fatal("未加载")
	}
	id.Set("next")
	tt.Frame()
	select {
	case <-old.Done():
	case <-time.After(time.Second):
		t.Fatal("旧请求未取消")
	}
	waitText(t, tt, "next")
	close(release)
	<-finished
	for range 4 {
		tt.Frame()
	}
	if tt.HasExactText("first") || !tt.HasExactText("next") {
		t.Fatal(tt.Texts())
	}
}

func TestLyricsFollowProgress(t *testing.T) {
	var lines []lyricLine
	for i := range 100 {
		lines = append(lines, lyricLine{int64(i * 1000), fmt.Sprintf("歌词 %d", i)})
	}
	p := ui.NewSignal[int64](0)
	tt := ui.NewTester(func() { lyricsView(lines, p.Get) }, 300, 180)
	defer tt.Close()
	for _, i := range []int{0, 78, 3} {
		p.Set(int64(i * 1000))
		tt.Frame()
		tt.Frame()
		if _, ok := tt.Find(lines[i].Text); !ok {
			t.Fatalf("%d: %q", i, tt.Texts())
		}
	}
}
