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
		if r.URL.Path != "/player/online-tracks" {
			t.Fatalf("意外请求 %s", r.URL.Path)
		}
		var body struct {
			SongIDs []string `json:"songIds"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		onlineRequests = append(onlineRequests, body.SongIDs)
		songs := make([]savedOnlineSong, 0, len(body.SongIDs))
		for i := len(body.SongIDs) - 1; i >= 0; i-- {
			id := body.SongIDs[i]
			if id == "online:missing" {
				continue
			}
			songs = append(songs, savedOnlineSong{ID: id, Title: "在线" + id, DurationMS: 3000, Path: "muslx://wy/YQ", CoverURI: "cover"})
		}
		data, _ := json.Marshal(map[string]any{"songs": songs})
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
	if len(data) != 3 || data["a"].ID != "a" || data["z"].ID != "z" || data["x"].ID != "x" {
		t.Fatal(data)
	}
	if track := data["a"]; !track.HasCover || track.QualityLabel != "SQ" || track.Title != "alpha" {
		t.Fatal(track)
	}
	if track := data["z"]; track.HasCover || track.QualityLabel != "MP3" || track.DurationMs != 1500 {
		t.Fatal(track)
	}
	if track := data["x"]; track.HasCover || track.QualityLabel != "WAV" {
		t.Fatal(track)
	}

	ids := []string{"online:b", "z", "online:a", "online:missing", "0", "online:b"}
	data, err = loadQueueTracks(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(onlineRequests) != 1 || !slices.Equal(onlineRequests[0], []string{"online:b", "online:a", "online:missing"}) {
		t.Fatal(onlineRequests)
	}
	var got []string
	for _, id := range ids {
		if track, ok := data[id]; ok {
			got = append(got, track.ID)
		}
	}
	if !slices.Equal(got, []string{"online:b", "z", "online:a", "online:b"}) {
		t.Fatal(got)
	}

	currentCatalog.mu.Lock()
	previous := currentCatalog.pages
	currentCatalog.pages = []catalogPage{{batches: [][]savedOnlineSong{{
		{ID: "online:a", Title: "旧标题", Path: "muslx://wy/YQ"},
		{ID: "online:missing", Title: "缓存曲目", Path: "muslx://wy/Yg"},
	}}}}
	currentCatalog.mu.Unlock()
	t.Cleanup(func() {
		currentCatalog.mu.Lock()
		currentCatalog.pages = previous
		currentCatalog.mu.Unlock()
	})
	data, err = loadQueueTracks(ctx, []string{"online:a", "online:missing"})
	if err != nil || len(data) != 2 || data["online:a"].Title != "在线online:a" || data["online:missing"].Title != "缓存曲目" {
		t.Fatalf("应优先使用播放会话，缺失时才从缓存补齐，得到 %v，错误 %v", data, err)
	}
}

func TestLoadQueueTracksKeepsOnlineOnLocalFailure(t *testing.T) {
	db, _ := testRoomLibrary(t)
	if _, err := db.Exec("ALTER TABLE songs RENAME TO unavailable_songs"); err != nil {
		t.Fatal(err)
	}
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		body := `{"songs":[{"id":"online:active","title":"在线曲目","path":"muslx://wy/YQ"}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	found, err := loadQueueTracks(t.Context(), []string{"a", "online:active"})
	if err == nil || len(found) != 1 || found["online:active"].Title != "在线曲目" {
		t.Fatalf("本地读取失败应保留在线曲目和错误，得到 %v，错误 %v", found, err)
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

func TestHistoryQueueCombinesLocalSessionAndSavedTracks(t *testing.T) {
	testRoomLibrary(t)
	writePersonal(t, map[string]any{"recent_plays": `{"entries":[
 {"songId":"online:saved","title":"历史","playedAt":"4102444800000","onlineTrack":{"sourceId":"online","path":"muslx://wy/e30"}},
 {"songId":"online:active","title":"旧版本","playedAt":"4102444800000","onlineTrack":{"sourceId":"online","path":"muslx://wy/e30"}},
 {"songId":"online:expired","title":"过期","playedAt":"1","onlineTrack":{"sourceId":"online","path":"muslx://wy/e30"}}
 ]}`})
	previous := local
	t.Cleanup(func() { local = previous })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/player/online-tracks" {
			t.Fatalf("意外请求 %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"songs":[{"id":"online:active","title":"会话","sourceId":"online","path":"muslx://wy/e30?q=flac"}]}`))}, nil
	})}
	ids := []string{"online:saved", "a", "0", "online:active", "online:expired", "z"}
	q, err := historyPlaybackQueue(t.Context(), "online:saved", ids)
	if err != nil || !slices.Equal(q.Queue, []string{"online:saved", "a", "online:active", "z"}) || len(q.Online) != 2 || q.Online[1].Title != "会话" {
		t.Fatal(q, err)
	}
	if _, err = historyPlaybackQueue(t.Context(), "online:expired", ids); err == nil {
		t.Fatal("允许播放过期历史")
	}
}
