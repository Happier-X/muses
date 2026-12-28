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
