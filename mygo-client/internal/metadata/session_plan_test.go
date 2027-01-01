package metadata

import (
	"encoding/json"
	"slices"
	"strconv"
	"testing"

	"muses/mygo-client/internal/contract"
)

func TestDecodedStrings(t *testing.T) {
	for _, input := range []any{
		nil, []any(nil), []any{}, []any{"中文", nil, "", json.Number("12"), false, "中文"},
		[]string{"a", "b"}, "非法数组",
	} {
		want, got := as[[]string](input), decodedStrings(input)
		if (want == nil) != (got == nil) || !slices.Equal(want, got) {
			t.Fatalf("输入 %#v，期望 %#v，得到 %#v", input, want, got)
		}
	}
}

func TestQueueItemsCompatibility(t *testing.T) {
	for _, raw := range []any{nil, []any{}, []string{"甲", "乙", "甲"}, []any{"甲", nil, 1, "乙", "甲"}} {
		want := decodedStrings(raw)
		ids := queueItems(raw)
		if ids.len() != len(want) {
			t.Fatal(raw)
		}
		for i, id := range want {
			if ids.at(i) != id || ids.index(id) != slices.Index(want, id) {
				t.Fatal(raw, i)
			}
		}
	}
}

func BenchmarkPlaySelection(b *testing.B) {
	var binding string
	for _, method := range contract.Methods {
		if method.Name == "playSelection" {
			binding = method.ID()
			break
		}
	}
	ids := make([]string, 4096)
	types := make([]string, len(ids))
	for i := range ids {
		ids[i], types[i] = "song-"+strconv.Itoa(i), "LOCAL"
	}
	data, err := json.Marshal(object{
		"op": "metadata", "action": "workflow", "stage": "binding", "binding": binding,
		"arguments": object{"items": ids, "types": types, "id": nil, "known": ids[:2048]},
	})
	if err != nil {
		b.Fatal(err)
	}
	var result struct {
		Action    string
		Additions []int
	}
	if err := json.Unmarshal(Dispatch(data), &result); err != nil || result.Action != "append" || len(result.Additions) != 2048 {
		b.Fatalf("追加结果异常 %v %s %d", err, result.Action, len(result.Additions))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Dispatch(data)
	}
}

func TestSessionSelectionChanges(t *testing.T) {
	items := []any{"a", "b", "a", "c"}
	for _, tc := range []struct {
		id        any
		known     []any
		action    string
		index     int
		additions []int
	}{
		{nil, nil, "initialize", -1, []int{0, 1, 2, 3}},
		{nil, []any{"b", "c"}, "append", -1, []int{0, 2}},
		{nil, items, "skip", -1, []int{}},
		{"a", nil, "replace", 0, []int{}},
		{"x", nil, "skip", -1, []int{}},
	} {
		m := object{"cmd": "selection", "items": items, "types": []any{"LOCAL", "ONLINE"}, "id": tc.id, "known": tc.known}
		out := sessionPlan(m).(object)
		if m["cmd"] != "selection" {
			t.Fatal("选择操作不应改写请求")
		}
		got := out["additions"].([]int)
		if out["action"] != tc.action || out["index"] != tc.index || out["online"] != true || out["append"] != (tc.action == "append") || got == nil || !slices.Equal(got, tc.additions) {
			t.Fatalf("选择队列 %v 得到 %v", tc, out)
		}
	}
	remove := object{"cmd": "remove", "items": items, "known": []any{"a", "c"}}
	if got := sessionPlan(remove).([]int); !slices.Equal(got, []int{3, 2, 0}) {
		t.Fatalf("删除下标应倒序，得到 %v", got)
	}
}
