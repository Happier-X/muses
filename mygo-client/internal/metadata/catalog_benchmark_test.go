package metadata

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// 同一首歌的多个发行版本，模拟审核先查标题、再从缓存查候选。
func BenchmarkCatalogLookup(b *testing.B) {
	rows := make([]any, 0, 15)
	for i := range 15 {
		id := strconv.Itoa(i)
		rows = append(rows, object{"id": id, "title": "同名歌曲", "length": 180000,
			"artist-credit": []any{object{"name": "歌手"}},
			"releases":      []any{object{"id": "12345678-1234-1234-1234-123456789012", "title": "专辑" + id, "unused": strings.Repeat("x", 1024)}}})
	}
	r := request{Source: "mb", Session: b.Name(), Now: 1000, Title: "同名歌曲", Artist: "歌手", Album: "专辑7", Stage: "search", Candidates: true}
	scope := "catalog:mb:" + r.Session
	defer memo(object{"cmd": "clear", "scope": scope})
	if r.catalogSearch(object{"recordings": rows}) == nil {
		b.Fatal("无法建立缓存")
	}
	memos.Lock()
	stored := memos.buckets[scope].bytes
	memos.Unlock()
	r.Stage = "lookup"
	b.ReportAllocs()
	for b.Loop() {
		result := r.catalogSearch(nil)
		if len(obj(result)["hits"].([]object)) != len(rows) {
			b.Fatal("缓存未命中")
		}
		if _, err := json.Marshal(result); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(stored), "B/cache")
}
