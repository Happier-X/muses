package main

import (
	"encoding/base64"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func queueSearchFixture(t testing.TB, batches ...[]savedOnlineSong) map[string]string {
	t.Helper()
	currentCatalog.mu.Lock()
	previous := currentCatalog.pages
	currentCatalog.pages = []catalogPage{{id: "queue-search", batches: batches}}
	currentCatalog.mu.Unlock()
	t.Cleanup(func() {
		currentCatalog.mu.Lock()
		currentCatalog.pages = previous
		currentCatalog.mu.Unlock()
	})
	return map[string]string{"scope": "search", "pageId": "queue-search", "songId": "a"}
}

func TestQueueReferenceSizes(t *testing.T) {
	for _, size := range []int{1, 2, 3, 1023, 1024, 1025, 8192} {
		encoded := base64.URLEncoding.EncodeToString([]byte(strings.Repeat("x", size)))
		for _, value := range []string{encoded, strings.TrimRight(encoded, "="), encoded[:1] + "\r\n" + encoded[1:]} {
			if !validTrackReference("muslx://wy/"+value+"?q=flac") || validTrackReference("muslx://wy/"+value+"!") {
				t.Fatalf("引用长度 %d 的校验结果错误", size)
			}
		}
	}
}

func TestQueueSearchFilterSnapshot(t *testing.T) {
	a := savedOnlineSong{ID: "a", Path: "muslx://wy/e30=?q=flac"}
	b := savedOnlineSong{ID: "b", Path: "muslx://wy/" + base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("长引用", 1024)))}
	bad := savedOnlineSong{ID: "bad", Path: "muslx://wy/%%%"}
	first := []savedOnlineSong{bad, a}
	second := []savedOnlineSong{b, bad, a}
	args := queueSearchFixture(t, first, second)
	for range 2 {
		q, err := resolvePlaybackQueue(t.Context(), args)
		if err != nil || !slices.Equal(q.Queue, []string{"a", "b", "a"}) || !slices.Equal(q.Online, []savedOnlineSong{a, b, a}) {
			t.Fatal("过滤后应保留跨页顺序、重复引用及原始音质", err)
		}
		q.Online[0].Title = "播放快照"
	}
	if !slices.Equal(first, []savedOnlineSong{bad, a}) || !slices.Equal(second, []savedOnlineSong{b, bad, a}) {
		t.Fatal("过滤不应改写搜索页面")
	}
	args["songId"] = "bad"
	if _, err := resolvePlaybackQueue(t.Context(), args); err == nil {
		t.Fatal("不能播放被过滤的曲目")
	}
}

func BenchmarkQueueSearchPlayback(b *testing.B) {
	batches := make([][]savedOnlineSong, 12)
	for i := range batches {
		for j := range 100 {
			id := strconv.Itoa(i*100 + j)
			raw := `{"id":"` + id + `","name":"` + strings.Repeat("歌曲", 32) + `"}`
			path := "muslx://wy/" + base64.RawURLEncoding.EncodeToString([]byte(raw)) + "?src=online&q=flac"
			batches[i] = append(batches[i], savedOnlineSong{ID: id, Path: path})
		}
	}
	args := queueSearchFixture(b, batches...)
	args["songId"] = "1199"
	b.ReportAllocs()
	for b.Loop() {
		q, err := resolvePlaybackQueue(b.Context(), args)
		if err != nil || len(q.Queue) != 1200 || len(q.Online) != 1200 {
			b.Fatal(err)
		}
	}
}

func TestQueueSharedIDs(t *testing.T) {
	queue := []string{"甲", "乙", "甲"}
	if !sameQueueIDs(queue, queue) || !sameQueueIDs(queue, slices.Clone(queue)) || !sameQueueIDs(nil, []string{}) {
		t.Fatal("相同队列或空队列应复用")
	}
	if sameQueueIDs(queue, queue[:2]) || sameQueueIDs(queue, []string{"甲", "甲", "乙"}) || sameQueueIDs(queue[:2], queue[1:]) {
		t.Fatal("增删、重排和不同起点的切片必须重新比较")
	}
}

func BenchmarkQueueSharedIDs(b *testing.B) {
	queue := make([]string, 10000)
	for i := range queue {
		queue[i] = strconv.Itoa(i)
	}
	shared := queue
	for b.Loop() {
		if !sameQueueIDs(queue, shared) {
			b.Fatal("队列不一致")
		}
	}
}
