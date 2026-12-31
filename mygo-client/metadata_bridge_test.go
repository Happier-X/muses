package main

import (
	"context"
	"encoding/json"
	"muses/mygo-client/internal/contract"
	metasearch "muses/mygo-client/internal/metadata"
	"strconv"
	"strings"
	"testing"
)

func TestCatalogMetadataRouting(t *testing.T) {
	for _, input := range []string{
		`{"op":"metadata","action":"workflow","stage":"sessionPlan","cmd":"append","items":["乙","甲","乙"],"known":["甲"]}`,
		`{"stage":"sessionPlan","cmd":"queue","position":9007199254740993,"id":"甲","items":["甲"],"action":"workflow","op":"metadata"}`,
		`{"op":"metadata","action":"workflow","stage":"binding","binding":"过期","arguments":{}}`,
		`{"op":"metadata","action":"workflow","stage":false,"cmd":"append"}`,
		`{"op":"metadata","action":{},"stage":"sessionPlan"}`,
	} {
		data := []byte(input)
		want := string(metasearch.Dispatch(data))
		if got := string(catalogDispatch(t.Context(), data, nil)); got != want {
			t.Fatalf("宿主与直接调用结果不同，得到 %s，期望 %s，请求 %s", got, want, input)
		}
	}
}

func TestCatalogCommandLimits(t *testing.T) {
	// 未使用元数据协议的命令可以自行决定 action、stage 的类型。
	cmd, ok := parseCatalogRequest([]byte(`{"op":"tracks","ids":["甲"],"action":{"name":"选择"},"stage":1}`))
	if !ok || cmd.Op != "tracks" || len(cmd.IDs) != 1 || cmd.IDs[0] != "甲" {
		t.Fatalf("其他命令的字段被误判 %+v", cmd)
	}
	for _, input := range []string{`{"op":"tracks","ids":1}`, `{"op":"metadata"}{}`, `{"op":`} {
		if _, ok := parseCatalogRequest([]byte(input)); ok {
			t.Fatalf("不应接受 %s", input)
		}
	}
	for _, op := range []string{"tracks", "metadata", "parseLyrics", "scriptStore", "libraryRepository", "sourceManager", "downloadTags"} {
		data := []byte(`{"op":"` + op + `"}`)
		data = append(data, strings.Repeat(" ", 1<<20-len(data))...)
		if _, ok := parseCatalogRequest(data); !ok {
			t.Fatalf("%s 在大小边界应可用", op)
		}
		if _, ok := parseCatalogRequest(append(data, ' ')); ok != (op != "tracks") {
			t.Fatalf("%s 超过普通请求上限时判断有误", op)
		}
	}
}

func BenchmarkCatalogQueueChanges(b *testing.B) {
	var binding string
	for _, method := range contract.Methods {
		if method.Name == "queueChanges" {
			binding = method.ID()
			break
		}
	}
	items := make([]string, 10000)
	for i := range items {
		items[i] = "在线歌曲-编号-" + strconv.Itoa(i)
	}
	data, err := json.Marshal(map[string]any{
		"op": "metadata", "action": "workflow", "stage": "binding", "binding": binding,
		"arguments": map[string]any{"cmd": "append", "items": items, "known": items[:9999]},
	})
	if err != nil {
		b.Fatal(err)
	}
	ctx := b.Context()
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if got := string(catalogDispatch(ctx, data, nil)); got != "[9999]" {
			b.Fatal(got)
		}
	}
}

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
