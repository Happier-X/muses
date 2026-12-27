package main

import (
	"strconv"
	"testing"
)

func TestQueueLibraryIndex(t *testing.T) {
	data := &library{Songs: []song{{ID: "a"}, {ID: "b"}, {ID: "a", Title: "更新"}}}
	index := queueLibraryIndex(data)
	if len(index) != 2 || index["a"] != &data.Songs[2] || index["b"] != &data.Songs[1] || index["未知"] != nil {
		t.Fatal("应引用当前曲库快照，重复编号以最后一条为准")
	}
	if len(queueLibraryIndex(nil)) != 0 {
		t.Fatal("空曲库应返回空索引")
	}
}

func BenchmarkQueueLibraryIndex(b *testing.B) {
	data := &library{Songs: make([]song, 10000)}
	for i := range data.Songs {
		data.Songs[i] = song{ID: strconv.Itoa(i), Title: "曲目", Artist: "歌手", Album: "专辑"}
	}
	b.ReportAllocs()
	for b.Loop() {
		if len(queueLibraryIndex(data)) != len(data.Songs) {
			b.Fatal("队列索引缺少曲目")
		}
	}
}
