package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestHistoryListDecodeCompatibility(t *testing.T) {
	const data = `{"version":"1","ENTRIES":[null,2,{"songId":1},{"songId":"a","title":"旧","TITLE":"新","playedAt":"22","onlineTrack":{"id":1}},
		{"songId":"b","title":null,"playedAt":23},{"songId":"c","title":"丙","playedAt":24.5},
		{"songId":"d","title":"","subtitle":"副标题","coverUri":" 图 ","playedAt":25}],"future":true}`
	want := []recentRecord{{SongID: "a", Title: "新", PlayedAt: 22}, {SongID: "d", Subtitle: "副标题", HasCover: true, PlayedAt: 25}}
	if got, err := decodeRecent(t.Context(), data); err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
	for _, raw := range []string{"", "null", "{}", `{"entries":null}`, `{"entries":[{}],"entries":[]}`} {
		if rows, err := decodeRecent(t.Context(), raw); err != nil || len(rows) != 0 {
			t.Fatal(raw, rows, err)
		}
	}
	for _, raw := range []string{data + "{}", data[:len(data)-1], `{"entries":{}}`, `{"entries":[{"songId":"a","title":"甲","playedAt":"22"},]}`} {
		if rows, err := decodeRecent(t.Context(), raw); err == nil || rows != nil {
			t.Fatal("损坏的快照不能返回部分结果", raw, rows)
		}
	}
}

func TestStatisticsOrderedValues(t *testing.T) {
	var stats storedStats
	if err := json.Unmarshal([]byte(`{"songs":{"b":{"title":"甲","playCount":"3"},"a":{"title":"乙"},"b":{"title":"丙"},"x":{}}}`), &stats); err != nil {
		t.Fatal(err)
	}
	want := []rankedSong{{SongID: "b", Title: "甲", PlayCount: 3}, {SongID: "a", Title: "乙"}, {SongID: "b", Title: "丙"}}
	if got := stats.device().Songs; !slices.Equal(got, want) {
		t.Fatal(got)
	}
	for _, raw := range []string{`{"songs":null}`, `{"songs":[]}`, `{"songs":{"y":{"title":2}}}`} {
		if json.Unmarshal([]byte(raw), &stats) == nil {
			t.Fatal("不应接受损坏的统计", raw)
		}
	}
}

func BenchmarkHistoryListDecode(b *testing.B) {
	for _, size := range []int{0, 1024} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			rows := make([]string, 2000)
			ref := strings.Repeat("a", size)
			for i := range rows {
				rows[i] = fmt.Sprintf(`{"songId":"%d","title":"曲名","subtitle":"歌手","playedAt":"123","onlineTrack":{"path":"%s"}}`, i, ref)
			}
			raw := `{"entries":[` + strings.Join(rows, ",") + `]}`
			for b.Loop() {
				if got, err := decodeRecent(b.Context(), raw); err != nil || len(got) != len(rows) {
					b.Fatal(err, len(got))
				}
			}
		})
	}
}

func BenchmarkStatisticsDecode(b *testing.B) {
	rows := make([]string, 300)
	for i := range rows {
		rows[i] = fmt.Sprintf(`"%d":{"title":"曲名","subtitle":"歌手","playCount":"34"}`, i)
	}
	raw := []byte(`{"songs":{` + strings.Join(rows, ",") + `}}`)
	for b.Loop() {
		var stats storedStats
		if err := json.Unmarshal(raw, &stats); err != nil || len(stats.device().Songs) != len(rows) {
			b.Fatal(err)
		}
	}
}
