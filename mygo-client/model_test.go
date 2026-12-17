package main

import "testing"

func TestCurrentQueueIndex(t *testing.T) {
	queue := []string{"a", "b", "a"}
	duplicate, stale := 2, 1
	for _, sample := range []struct {
		id    string
		index *int
		want  int
	}{{"a", &duplicate, 2}, {"a", &stale, 0}, {"b", nil, 1}, {"gone", &stale, -1}, {"", nil, -1}} {
		player := state{SongID: sample.id, Queue: queue, QueueIndex: sample.index}
		if got := player.currentQueueIndex(); got != sample.want {
			t.Errorf("曲目 %q 的位置为 %d，预期 %d", sample.id, got, sample.want)
		}
	}
}

func TestSearch(t *testing.T) {
	songs := []song{{ID: "a", Title: "晴天", Artist: "A+B", Album: "雨 & 风"}, {ID: "b", Title: "夜"}}
	for _, q := range []string{"晴", " a+b ", "& 风"} {
		if got := filter(songs, q); len(got) != 1 || got[0].ID != "a" {
			t.Fatalf("%q: %v", q, got)
		}
	}
	if len(filter(songs, " ")) != 2 || len(filter(songs, "雪")) != 0 {
		t.Fatal("空查询或无匹配结果错误")
	}
}
