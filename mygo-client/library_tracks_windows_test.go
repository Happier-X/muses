package main

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestLoadQueueTracksReadsLocalAndOnline(t *testing.T) {
	testRoomLibrary(t)
	var onlineRequests [][]string
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/library/queue-tracks" {
			t.Fatalf("意外请求 %s", r.URL.Path)
		}
		var body struct {
			SongIDs []string `json:"songIds"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		onlineRequests = append(onlineRequests, body.SongIDs)
		songs := make([]song, 0, len(body.SongIDs))
		for i := len(body.SongIDs) - 1; i >= 0; i-- {
			id := body.SongIDs[i]
			if id == "online:missing" {
				continue
			}
			songs = append(songs, song{ID: id, Title: "在线" + id, DurationMs: 3000, HasCover: true})
		}
		data, _ := json.Marshal(library{Songs: songs})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})}
	ctx := t.Context()
	data, err := loadQueueTracks(ctx, []string{"a", "0", "z", "a", "x", "不存在"})
	if err != nil {
		t.Fatal(err)
	}
	if len(onlineRequests) != 0 {
		t.Fatal("纯本地队列不应请求原服务", onlineRequests)
	}
	got := make([]string, len(data.Songs))
	for i, track := range data.Songs {
		got[i] = track.ID
	}
	if !slices.Equal(got, []string{"a", "z", "x"}) {
		t.Fatal(got)
	}
	if !data.Songs[0].HasCover || data.Songs[0].QualityLabel != "SQ" || data.Songs[0].Title != "alpha" {
		t.Fatal(data.Songs[0])
	}
	if data.Songs[1].HasCover || data.Songs[1].QualityLabel != "MP3" || data.Songs[1].DurationMs != 1500 {
		t.Fatal(data.Songs[1])
	}
	if data.Songs[2].HasCover || data.Songs[2].QualityLabel != "WAV" {
		t.Fatal(data.Songs[2])
	}

	data, err = loadQueueTracks(ctx, []string{"online:b", "z", "online:a", "online:missing", "0"})
	if err != nil {
		t.Fatal(err)
	}
	if len(onlineRequests) != 1 || !slices.Equal(onlineRequests[0], []string{"online:b", "online:a", "online:missing"}) {
		t.Fatal(onlineRequests)
	}
	got = got[:0]
	for _, track := range data.Songs {
		got = append(got, track.ID)
	}
	if !slices.Equal(got, []string{"online:b", "z", "online:a"}) {
		t.Fatal(got)
	}
}

func TestLoadQueueTrackUsesLocalDatabaseFirst(t *testing.T) {
	testRoomLibrary(t)
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("本地曲目不应请求 %s", r.URL.Path)
		return nil, nil
	})}
	track, err := loadQueueTrack(t.Context(), "a")
	if err != nil || track.ID != "a" || track.Title != "alpha" || !track.HasCover || track.QualityLabel != "SQ" {
		t.Fatal(track, err)
	}
}

func TestLoadQueueTrackFallsBackToOnlineService(t *testing.T) {
	testRoomLibrary(t)
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/library/queue-track" {
			t.Fatalf("意外请求 %s", r.URL.Path)
		}
		var args map[string]string
		if err := json.NewDecoder(r.Body).Decode(&args); err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(song{ID: args["songId"], Title: "在线曲", DurationMs: 1000, HasCover: true})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})}
	track, err := loadQueueTrack(t.Context(), "online:x")
	if err != nil || track.ID != "online:x" || track.Title != "在线曲" || !track.HasCover {
		t.Fatal(track, err)
	}
}
