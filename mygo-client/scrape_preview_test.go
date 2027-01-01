package main

import (
	"fmt"
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestScrapePreviewVirtualRows(t *testing.T) {
	data := &scrapeSnapshot{Stage: "preview", Revision: 10}
	for i := range 2000 {
		title := fmt.Sprintf("歌曲 %04d", i)
		data.Candidates = append(data.Candidates, scrapeCandidate{ID: title, Title: title, Fields: []string{"artist"}, ResolvedArtist: "歌手"})
	}
	var state *ui.Signal[*scrapeSnapshot]
	var sent map[string]any
	tt := ui.NewTester(func() {
		state = ui.NewSignal(data)
		expanded := ui.NewSignal("")
		scroll := ui.NewScrollState()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			scrapePreviewContent(state, scroll, expanded, func() bool { return false }, func(string, string) {}, func(a map[string]any) { sent = a }, func() {}, func(string) {})
		})
	}, 720, 600)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	if !tt.HasExactText("歌曲 0000") || tt.HasExactText("歌曲 1999") || len(tt.Texts()) > 300 {
		t.Fatalf("预览应只构建窗口附近的候选，当前有 %d 段文字", len(tt.Texts()))
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("查看变更")
	if !tt.HasExactText("核对候选") {
		t.Fatal("未展开候选")
	}
	next := *data
	next.Revision++
	next.Candidates = slices.Clone(data.Candidates)
	next.Candidates[1800].CheckedFields = []string{"artist"}
	state.Set(&next)
	tt.Frame()
	if !tt.HasExactText("核对候选") || !tt.HasExactText("已选 1 首 · 1 项变更") {
		t.Fatal("更新后展开状态或计数错误")
	}
	click("选择此首")
	if sent["revision"] != next.Revision || sent["id"] != "歌曲 0000" {
		t.Fatal(sent)
	}
	click("应用到 1 首")
	if sent["revision"] != next.Revision || sent["action"] != "apply" || len(sent["fields"].(map[string][]string)["歌曲 1800"]) != 1 {
		t.Fatal(sent)
	}
}

func TestScrapePreviewRetrySections(t *testing.T) {
	p := makePreview(&scrapeSnapshot{Stage: "preview", Unmatched: []scrapeMissingSong{{ID: "a"}}, NetworkFailed: []scrapeMissingSong{{ID: "b"}}})
	if p.pending != 2 || len(p.rows) != 4 || p.rows[1].key.id != "a" || p.rows[3].key.id != "b" {
		t.Fatal(p)
	}
}

func BenchmarkScrapePreview(b *testing.B) {
	data := &scrapeSnapshot{Stage: "preview", Candidates: make([]scrapeCandidate, 2000)}
	for i := range data.Candidates {
		data.Candidates[i] = scrapeCandidate{ID: fmt.Sprint(i), Fields: []string{"title", "artist"}}
	}
	for _, count := range []int{1, len(data.Candidates)} {
		for i := range count {
			data.Candidates[i].CheckedFields = data.Candidates[i].Fields
		}
		b.Run(fmt.Sprintf("已选%d首", count), func(b *testing.B) {
			for b.Loop() {
				makePreview(data)
			}
		})
	}
}
