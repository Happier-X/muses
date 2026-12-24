package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestMetadataCallback(t *testing.T) {
	for _, tc := range []struct{ source, stage, raw, want string }{
		{"tx", "txBody", `callback({"lyric":"[00:01.00]完整歌词"});`, "完整歌词"},
		{"lrclib", "exact", `{"syncedLyrics":"[00:01.00]同步歌词"}`, "同步歌词"},
		{"wy", "wyBody", `{"yrc":{"lyric":"[0,1000](0,1000,0)逐字歌词"}}`, "逐字歌词"},
	} {
		data, _ := json.Marshal(map[string]string{"op": "metadata", "action": "lyrics", "title": "示例歌曲", "source": tc.source, "stage": tc.stage, "raw": tc.raw})
		reply := catalogDispatch(context.Background(), data, nil)
		if !strings.Contains(string(reply), tc.want) {
			t.Errorf("%s: %s", tc.source, reply)
		}
	}
}

func TestLargeMetadataCallback(t *testing.T) {
	// 大批量回滚数据超过普通命令的限制，应该能完整往返。
	text := strings.Repeat("原文\n", 160000)
	doc := map[string]any{"version": 1, "journalId": "原始", "entries": []any{
		map[string]any{"songId": "s", "songBefore": map[string]any{"title": "标题", "lyrics": text}},
	}}
	data, _ := json.Marshal(map[string]any{"op": "metadata", "action": "writeback", "stage": "journal", "document": doc, "encode": true})
	if len(data) <= 1<<20 {
		t.Fatal(len(data))
	}
	var journal struct {
		Version string
		Entries []struct{ SongBefore struct{ Lyrics string } }
	}
	if err := json.Unmarshal(catalogDispatch(context.Background(), data, nil), &journal); err != nil || journal.Version != "1" || len(journal.Entries) != 1 || journal.Entries[0].SongBefore.Lyrics != text {
		t.Fatal(err)
	}
}
