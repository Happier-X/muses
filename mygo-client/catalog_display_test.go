package main

import (
	"strconv"
	"strings"
	"testing"
)

func TestCatalogLabelCompatibility(t *testing.T) {
	for _, tc := range []struct{ raw, quality, performance string }{
		{`{"catalogQuality":"SQ","catalogQuality":"H\u0051","originCoverType":"01"}`, "HQ", "原唱"},
		{`{"catalogQuality":[],"catalogPerformance":"original"}`, "", "原唱"},
		{`{"CatalogQuality":"SQ","originCoverType":1.0}`, "", ""},
		{`{"catalogQuality":"SQ","originCoverType":1}{}`, "", ""},
		{`{"catalogQuality":"SQ","originCoverType":null,"catalogPerformance":{}}`, "SQ", ""},
	} {
		got := (catalogSong{Platform: "wy", MusicInfoJSON: tc.raw}).displaySong()
		if got.QualityLabel != tc.quality || got.PerformanceLabel != tc.performance {
			t.Fatal(tc.raw, got)
		}
	}
}

func BenchmarkCatalogDisplay(b *testing.B) {
	rows := make([]catalogSong, 30)
	for i := range rows {
		rows[i] = catalogSong{Platform: "wy", SongID: strconv.Itoa(i), Name: "歌曲", MusicInfoJSON: `{"catalogQuality":"SQ","originCoverType":1,"album":{"id":123,"title":"专辑"},"artists":[{"name":"甲"},{"name":"乙"}],"extra":"` + strings.Repeat("字", 128) + `"}`}
	}
	for b.Loop() {
		got := appendCatalog(nil, rows)
		if len(got) != 30 || got[29].PerformanceLabel != "原唱" {
			b.Fatal("显示标签不完整")
		}
	}
}
