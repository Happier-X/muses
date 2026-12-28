package main

import (
	"slices"
	"strconv"
	"testing"
)

func TestQueueReferencesKeepOrderAndPriority(t *testing.T) {
	a := savedOnlineSong{ID: "a", Title: "当前", Path: "muslx://wy/e30"}
	b := savedOnlineSong{ID: "b", Title: "历史", Path: "muslx://wy/e30"}
	old := a
	old.Title = "旧版本"
	got := queueReferences([]string{"b", "a", "未知", "b"},
		[]savedOnlineSong{a, {ID: "b", Path: "失效"}},
		[]savedOnlineSong{old, b})
	if !slices.Equal(got, []savedOnlineSong{b, a, b}) {
		t.Fatal(got)
	}
}

func BenchmarkQueueReferences(b *testing.B) {
	history := make([]savedOnlineSong, 10000)
	for i := range history {
		history[i] = savedOnlineSong{ID: "online:" + strconv.Itoa(i), Path: "muslx://wy/e30"}
	}
	ids := []string{history[9999].ID, history[4200].ID}
	b.ReportAllocs()
	for b.Loop() {
		if len(queueReferences(ids, history)) != len(ids) {
			b.Fatal("未补齐在线曲目")
		}
	}
}
