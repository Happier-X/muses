package metadata

import (
	"encoding/json"
	"muses/mygo-client/internal/contract"
	"reflect"
	"strings"
	"testing"
)

func TestRetryLyricsDistinct(t *testing.T) {
	rows := []any{
		object{"text": "主歌", "source": "甲", "format": "lrc"},
		object{"text": "主歌", "source": "甲", "format": "lrc", "translationText": nil},
		object{"text": "主歌", "source": "甲", "format": "lrc", "translationText": ""},
		object{"text": "主歌", "source": "甲", "format": "lrc", "translationText": "译文"},
		object{"text": "主歌", "source": "乙", "format": "lrc"},
		object{"text": "主歌", "source": "甲", "format": "ttml"},
	}
	for _, extra := range []object{rows[1].(object), {"text": "主歌", "source": "甲", "format": "lrc", "extra": true},
		{"text": "主歌", "source": "甲", "format": "lrc", "translationText": []any{"译文"}}} {
		all := append(append([]any{}, rows...), extra, rows[0], rows[3])
		if !reflect.DeepEqual(distinctLyrics(all), distinctRows(all)) {
			t.Fatal("重试歌词去重改变了字段或顺序", extra)
		}
	}
}

func BenchmarkRetryLyricsDistinct(b *testing.B) {
	row := object{"text": strings.Repeat("歌词", 4096), "format": "lrc", "source": "甲"}
	rows := []any{row, row}
	for name, distinct := range map[string]func([]any) []any{"完整编码": distinctRows, "字段比较": distinctLyrics} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if len(distinct(rows)) != 1 {
					b.Fatal("去重失败")
				}
			}
		})
	}
}

func TestSearchDiagnosticSummary(t *testing.T) {
	failure := object{"source": "kw", "kind": "NETWORK"}
	for _, tc := range []struct {
		dimension, status, want string
		count                   int
		checked                 bool
	}{
		{"TEXT", "OK", "OK", 3, false},
		{"COVER", "OK", "UNVERIFIED", 1, false},
		{"COVER", "OK", "OK", 1, true},
		{"LYRICS", "NETWORK", "FAILED", 0, false},
		{"LYRICS", "NO_MATCH", "NO_MATCH", 0, false},
	} {
		m := object{"cmd": "diagnostic", "target": object{"dimension": tc.dimension, "source": "kw"}, "checked": tc.checked}
		m["result"] = object{strings.ToLower(tc.dimension): object{"status": tc.status, "items": make([]object, tc.count), "sourceFailures": []object{failure}}}
		full := step(t, "searchPlan", m)
		m["result"] = object{"status": tc.status, "count": tc.count, "failure": failure}
		got := step(t, "searchPlan", m)
		if !reflect.DeepEqual(got, full) || val(got, "status") != tc.want || integer(get(got, "candidateCount")) != tc.count {
			t.Fatalf("%s 诊断摘要与完整结果不一致：%v，原结果 %v", tc.dimension, got, full)
		}
	}
}

func TestSearchTextDimension(t *testing.T) {
	query := object{"songId": "甲", "title": "歌曲", "artist": "歌手", "durationSec": 180}
	groups := []object{
		{"provider": "KW", "hits": []object{
			{"title": "  ", "album": nil},
			{"title": "歌曲", "artist": "歌手", "durationSec": 250},
			{"title": "歌曲", "artist": "歌手", "versionInfo": "现场版"},
		}},
		{"provider": "WY", "hits": []object{
			{"title": "歌曲", "artist": "歌手", "source": "KW", "durationSec": 180, "candidateId": "1"},
			{"title": " 歌曲 ", "artist": "歌手", "durationSec": 180, "candidateId": "1"},
			{"title": "歌曲", "artist": "歌手", "durationSec": 180, "candidateId": "2"},
		}},
		{"provider": "TX", "hits": []object{
			{"title": "歌曲", "artist": "歌手", "durationSec": 180, "candidateId": "1"},
		}},
	}
	// 以原来的逐来源过滤、独立排序、维度汇总三步为对照。
	var rows []any
	for _, group := range groups {
		clean := step(t, "searchPlan", object{"cmd": "hits", "dimension": "TEXT", "provider": group["provider"], "hits": group["hits"]})
		rows = append(rows, list(clean)...)
	}
	failures := []object{{"source": "kg"}, {"source": "kg"}}
	var binding string
	for _, method := range contract.Methods {
		if method.Name == "discoverDimension" {
			binding = method.ID()
		}
	}
	for _, limit := range []int{1, 3, 50} {
		raw, err := json.Marshal(object{"action": "text", "stage": "rank", "query": query, "hits": rows, "max": limit})
		if err != nil {
			t.Fatal(err)
		}
		var indices []int
		if !decode(Dispatch(raw), &indices) {
			t.Fatal("原排序结果解析失败")
		}
		var ranked []any
		for _, i := range indices {
			ranked = append(ranked, rows[i])
		}
		want := step(t, "discover", object{"cmd": "dimension", "dimension": "TEXT", "items": ranked, "failures": failures, "aborted": true})
		got := step(t, "binding", object{"binding": binding, "arguments": object{
			"dimension": "TEXT", "query": query, "limit": limit, "items": groups, "failures": failures, "aborted": true,
		}})
		if !reflect.DeepEqual(got, want) || len(list(got, "items")) != min(limit, 5) ||
			val(at(got, 0, "items"), "source") != "WY" || val(got, "status") != "OK" {
			t.Fatalf("上限 %d 的跨来源排序不一致：%v，原结果 %v", limit, got, want)
		}
	}
}

func TestSearchTextDimensionEmpty(t *testing.T) {
	for _, tc := range []struct {
		aborted, failed bool
		status          string
	}{{false, false, "NO_MATCH"}, {false, true, "NETWORK"}, {true, true, "ABORTED"}} {
		m := object{"cmd": "dimension", "dimension": "TEXT", "query": object{"title": "歌曲"}, "limit": 10,
			"items": []object{{"provider": "KW", "hits": []object{{"artist": " "}}}}, "aborted": tc.aborted}
		if tc.failed {
			m["failures"] = []object{{"source": "kw"}}
		}
		result := step(t, "discover", m)
		if val(result, "status") != tc.status || !reflect.DeepEqual(list(result, "items"), []any{}) {
			t.Fatalf("空候选应返回 %s 和空数组：%v", tc.status, result)
		}
	}
}

func TestSearchDimensionWithoutTextQuery(t *testing.T) {
	for _, method := range contract.Methods {
		if method.Name != "discoverDimension" {
			continue
		}
		for _, dim := range []string{"COVER", "LYRICS"} {
			rows := []object{{"remoteUrl": "https://example.com/a"}, {"remoteUrl": "https://example.com/b"}}
			if dim == "LYRICS" {
				rows = []object{{"format": "lrc"}, {"format": "ttml"}}
			}
			got := step(t, "binding", object{"binding": method.ID(), "arguments": object{
				"dimension": dim, "query": nil, "limit": 2, "items": rows, "failures": []object{}, "aborted": false,
			}})
			want := step(t, "discover", object{"cmd": "dimension", "dimension": dim, "items": rows})
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s 的非文本候选不应进入文本排序：%v", dim, got)
			}
		}
		return
	}
	t.Fatal("缺少搜索维度绑定")
}
