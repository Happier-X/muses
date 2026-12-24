package main

import (
	"testing"
)

func TestScrapeQueueKeepsOfflineSongsAndOrder(t *testing.T) {
	testRoomLibrary(t)
	ids := []string{"a", "0", "not-found", "z"}
	for range 901 {
		ids = append(ids, "x")
	}
	rows, err := readScrapeTracks(t.Context(), ids)
	if err != nil || len(rows) != len(ids) {
		t.Fatal(len(rows), err)
	}
	for i, id := range ids {
		if rows[i].ID != id {
			t.Fatal(i, rows[i])
		}
	}
	if !rows[0].HasCover || rows[1].Title != "失效" || rows[2].Title != "待刮削歌曲" || rows[3].Title != "Alpha" || rows[904].Title != "其他" {
		t.Fatal(rows[:4])
	}
	playable, err := loadPlayableSongs(t.Context(), ids)
	if err != nil || len(playable) != 3 || playable["0"].ID != "" {
		t.Fatal(playable, err)
	}
}
