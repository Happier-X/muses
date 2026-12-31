package metadata

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestReviewSearchInput(t *testing.T) {
	current := object{"keyword": object{"title": "新输入"}, "sources": object{"lyrics": "TX"}}
	previous := object{"keyword": object{"title": "上次检索"}, "sources": object{"lyrics": "WY"}}
	m := object{"cmd": "search", "phase": "review", "keyword": current["keyword"], "sources": current["sources"], "previous": previous, "failures": 1}
	if v := step(t, "reviewSession", m); !reflect.DeepEqual(v, current) {
		t.Fatal(v)
	}
	m["retry"] = true
	if v := step(t, "reviewSession", m); !reflect.DeepEqual(v, previous) {
		t.Fatal(v)
	}
	for k, v := range (object{"phase": "writing", "busy": true, "failures": 0}) {
		old := m[k]
		m[k] = v
		if result := reviewSession(m); result != nil {
			t.Fatal(k, result)
		}
		m[k] = old
	}
}

func TestReviewSnapshotReusesSnippets(t *testing.T) {
	raw := "[00:01]第一句\n[00:02]第二句\n[00:03]第三句\n[00:04]只在详情显示"
	items := []object{{"source": "wy", "format": "LRC", "text": raw, "translationText": "不显示译文"}, {"source": "tx", "format": "ttml", "text": "<tt/>"}, {"text": " "}}
	state := object{"song": object{"title": "标题"}, "lyrics": object{"items": items}, "selectedLyricsIndex": 0}
	req := object{"page": "review", "state": state}
	first := step(t, "reviewSnapshot", req)
	previews := list(first, "lyrics")
	if len(previews) != 3 || get(previews[0], "snippet") != "第一句\n第二句\n第三句" || get(previews[0], "text") != nil || get(previews[1], "kind") != "格式待核对" || get(previews[2], "usable") != false {
		t.Fatal(first)
	}
	req["previews"] = previews
	state["lyrics"] = object{"items": []any{}}
	if next := step(t, "reviewSnapshot", req); !reflect.DeepEqual(first, next) {
		t.Fatal("缓存命中后审核状态改变", first, next)
	}
	for i, want := range []bool{true, true, false, false} {
		state["selectedLyricsIndex"] = i
		if got := step(t, "reviewSnapshot", req); (len(list(got, "available")) != 0) != want {
			t.Fatal(i, got)
		}
	}
}

func BenchmarkReviewSnapshot(b *testing.B) {
	raw := strings.Repeat("[00:01.00]text  \n", 512)
	items := make([]any, 12)
	for i := range items {
		items[i] = object{"text": raw, "format": "lrc", "source": "wy"}
	}
	s := object{"song": object{"title": "标题", "lyrics": raw}, "lyrics": object{"items": items}, "selectedLyricsIndex": 0}
	previews := list(reviewSnapshot(object{"page": "review", "state": s}), "lyrics")
	if len(previews) != len(items) {
		b.Fatal("缺少预览摘要")
	}
	for _, mode := range []string{"full", "summary"} {
		b.Run(mode, func(b *testing.B) {
			state := s
			if mode == "summary" {
				state = object{"song": object{"title": "标题"}, "lyrics": object{"items": []any{}}, "selectedLyricsIndex": 0}
			}
			data, _ := json.Marshal(object{"action": "workflow", "stage": "reviewSnapshot", "page": "review", "previews": previews, "state": state})
			var result object
			if !decode(Dispatch(data), &result) || len(list(result, "lyrics")) != len(items) {
				b.Fatal("丢失候选")
			}
			b.ReportAllocs()
			for b.Loop() {
				if len(Dispatch(data)) < 100 {
					b.Fatal("审核快照为空")
				}
			}
			b.ReportMetric(float64(len(data)), "bytes/request")
		})
	}
}
