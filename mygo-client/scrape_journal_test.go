package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestScrapeJournalBatches(t *testing.T) {
	current := `{"journalId":"new","entries":[{"songId":"pending","fileSaved":false,"songBefore":{"title":"未确认"}},{"songId":"ok","fileSaved":true,"createdAt":"今天","songBefore":{"title":"已确认","artist":"歌手"}},null]}`
	old := `{"journalId":"old","entries":[{"songId":"one","songBefore":{"title":"旧版"}},{"songId":"bad","changedFields":null,"songBefore":{"title":"无效"}}]}`
	saved := []string{current, "{", old}
	archive, _ := json.Marshal(saved)
	got := rollbackBatches(current, string(archive))
	if len(got) != 2 || got[0].Date != "今天" || len(got[0].Songs) != 1 || got[0].Songs[0] != (historySong{"ok", "已确认", "歌手"}) || len(got[1].Songs) != 1 || got[1].Songs[0].Title != "旧版" {
		t.Fatal(got)
	}
	for i := range 25 {
		saved = append(saved, strings.Replace(old, "old", fmt.Sprint(i), 1))
	}
	archive, _ = json.Marshal(saved)
	if got = rollbackBatches("", string(archive)); len(got) != 20 || got[19].ID != "17" {
		t.Fatal(got)
	}
	if got = rollbackBatches(current, "bad"); len(got) != 1 {
		t.Fatal(got)
	}
}

func TestScrapeJournalPreview(t *testing.T) {
	var preview scrapeHistoryPreview
	raw := `{"token":42,"changedFields":["lyrics","title","cover"],"before":{"title":"旧","artist":"旧歌手","lyricsLength":30},"current":{"title":"新","lyricsLength":22},"coverWritten":true,"coverSize":10,"historicalLyrics":"旧歌词"}`
	if err := json.Unmarshal([]byte(raw), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Token != 42 || len(preview.Changes) != 2 || preview.Changes[0] != (historyChange{"标题", "新", "旧"}) || preview.Changes[1] != (historyChange{"歌词", "当前 22 字", "历史 30 字"}) || !preview.HasHistoricalCover || preview.HistoricalLyrics != "旧歌词" {
		t.Fatal(preview)
	}
	for _, tc := range []struct {
		written bool
		size    any
		want    string
	}{{true, nil, "没有可靠"}, {true, 0, "无内嵌封面"}, {false, 10, "仅恢复曲库"}} {
		data, _ := json.Marshal(map[string]any{"changedFields": []string{"cover"}, "coverWritten": tc.written, "coverSize": tc.size})
		if err := json.Unmarshal(data, &preview); err != nil || preview.HasHistoricalCover || !strings.Contains(preview.CoverDescription, tc.want) {
			t.Fatal(preview, err)
		}
	}
}
