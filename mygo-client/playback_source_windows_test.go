package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLoadPlaybackSourceReadsLocalDatabase(t *testing.T) {
	testRoomLibrary(t)
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("本地曲目不应请求 %s", r.URL.Path)
		return nil, nil
	})}
	item, err := loadPlaybackSource(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	if item.Song == nil || item.Song.ID != "a" || item.Song.Title != "alpha" || !item.Song.HasCover ||
		item.Song.QualityLabel != "SQ" || item.SourceType != "LOCAL" || item.Location.Kind != "file" || item.Location.Path != "b.wav" {
		t.Fatalf("本地播放源不正确：%+v %+v", item, item.Song)
	}
}

func TestLoadPlaybackSourceFallsBackToService(t *testing.T) {
	testRoomLibrary(t)
	old := local
	t.Cleanup(func() { local = old })
	called := 0
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/library/playback-source" {
			t.Fatalf("意外请求 %s", r.URL.Path)
		}
		called++
		var args map[string]string
		if err := json.NewDecoder(r.Body).Decode(&args); err != nil {
			t.Fatal(err)
		}
		payload := map[string]any{
			"song":       song{ID: args["songId"], Title: "在线曲"},
			"sourceType": "ONLINE",
			"location":   map[string]string{"kind": "http", "url": "https://example.invalid/a.mp3"},
		}
		data, _ := json.Marshal(payload)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})}
	for _, id := range []string{"0", "不存在"} {
		item, err := loadPlaybackSource(t.Context(), id)
		if err != nil || item.Song == nil || item.Song.ID != id || item.SourceType != "ONLINE" || item.Location.Kind != "http" {
			t.Fatalf("%s: %+v %+v %v", id, item, item.Song, err)
		}
	}
	if called != 2 {
		t.Fatal("回退次数不正确", called)
	}
}
