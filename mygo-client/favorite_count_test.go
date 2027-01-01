package main

import (
	"strconv"
	"testing"
)

func BenchmarkMissingFavoriteCount(b *testing.B) {
	rows := make([]song, 2000)
	for i := range rows {
		rows[i] = song{ID: strconv.Itoa(i), Title: "全角ＡＢＣ歌曲" + strconv.Itoa(i), Artist: "歌手"}
	}
	for b.Loop() {
		if newFavoriteIndex().visitMissing(rows, nil) != len(rows) {
			b.Fatal("收藏数量错误")
		}
	}
}

func TestFavoriteCountMatchesDownload(t *testing.T) {
	rows := []song{{ID: "1", Title: "ＡＢＣ", Artist: "甲／乙"}, {ID: "2", Title: "abc", Artist: "乙 feat. 甲"}, {ID: "1", Title: "新版"}, {ID: "3"}, {ID: "4"}}
	got := missingFavorites(newFavoriteIndex(), rows)
	if count := newFavoriteIndex().visitMissing(rows, nil); count != 3 || len(got) != count || got[0] != rows[0] || got[1] != rows[3] || got[2] != rows[4] {
		t.Fatal(count, got)
	}
}
