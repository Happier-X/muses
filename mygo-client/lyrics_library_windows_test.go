package main

import (
	"net/http"
	"testing"
)

func TestLibraryLyricsWithoutEngine(t *testing.T) {
	db, _ := testRoomLibrary(t)
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		t.Fatal("曲库歌词不应请求引擎", r.URL)
		return nil, nil
	})}
	for format, raw := range map[string]string{"ttml": sampleTTML, "lrc": "[00:01]甲", "qrc": "[1000,500](0,500)甲", "yrc": "[1000,500](1000,500,0)甲", "krc": "[1000,500]<0,500,0>甲"} {
		if _, err := db.Exec("UPDATE songs SET lyrics=?,lyricsFormat=? WHERE id='z'", raw, format); err != nil {
			t.Fatal(err)
		}
		lines, err := loadLyrics(t.Context(), "z")
		if err != nil || len(lines) == 0 || lines[0].MS != 1000 {
			t.Fatalf("%s: %v %v", format, lines, err)
		}
	}
}
