package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"testing"
)

func profileLibrary(n int) map[string]recLibrarySong {
	lib := make(map[string]recLibrarySong, n)
	for i := range n {
		id := strconv.Itoa(i)
		lib[id] = recLibrarySong{title: "曲目" + id, artist: "歌手" + strconv.Itoa(i%500), album: "专辑" + strconv.Itoa(i%2000), source: "LOCAL"}
	}
	return lib
}

func TestRecTopMatchesFullSort(t *testing.T) {
	counts := map[string]int{}
	for i := range 2000 {
		counts["名字"+strconv.Itoa(i)] = i%7 + 1
	}
	keys := slices.Sorted(maps.Keys(counts))
	slices.SortStableFunc(keys, func(a, b string) int { return counts[b] - counts[a] })
	for i, key := range keys {
		keys[i] = fmt.Sprintf("%s(%d)", key, counts[key])
	}
	for _, limit := range []int{0, 3, 12, 30, 2001} {
		if got := recTop(counts, limit, "%s(%d)"); !slices.Equal(got, keys[:min(limit, len(keys))]) {
			t.Fatal("排行或同分顺序变化", limit)
		}
	}
}

func TestRecommendationProfileSamplesAndIsolation(t *testing.T) {
	library := profileLibrary(200)
	library["重复"] = library["0"]
	p := makeRecProfile(library)
	seen := map[string]bool{}
	for _, sample := range p.samples {
		if seen[sample] {
			t.Fatal("重复样本", sample)
		}
		seen[sample] = true
	}
	if len(seen) != 60 || cap(p.samples) > 60 {
		t.Fatal("抽样未限制在六十首内")
	}
	id := recID("曲目0", "新歌手")
	p.owned.add(recID("曲目0", "其他歌手"))
	if !p.owned.contains(recID("曲目0", "其他"), false) || p.owned.contains(recID("曲目0", "其他"), true) {
		t.Fatal("同名曲目的精确与模糊匹配不一致")
	}
	pool := recommendationPool{Feedback: []recommendationFeedback{{Name: "曲目0", Artist: "新歌手", Liked: true}}}
	next := p.withPool(pool)
	if p.owned.contains(id, true) || !next.owned.contains(id, true) || p.weights[id.artist] != 0 || next.weights[id.artist] != 3 {
		t.Fatal("反馈污染了原画像")
	}
	if recName("甲（现场）[试听]") != "甲" || recName("A (Live)") != "a" {
		t.Fatal("版本标签处理不一致")
	}
}

func BenchmarkRecommendationProfile(b *testing.B) {
	library := profileLibrary(10000)
	b.Run("曲库", func(b *testing.B) {
		for b.Loop() {
			if len(makeRecProfile(library).samples) != 60 {
				b.Fatal("抽样数量错误")
			}
		}
	})
	p := makeRecProfile(library)
	pool := recommendationPool{Feedback: []recommendationFeedback{{Name: "曲目0", Artist: "新歌手", Liked: true}}}
	b.Run("反馈", func(b *testing.B) {
		for b.Loop() {
			if len(p.withPool(pool).weights) != 1 {
				b.Fatal("权重丢失")
			}
		}
	})
}
