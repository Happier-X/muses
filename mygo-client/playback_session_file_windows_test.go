package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func seedPlaybackSongs(t *testing.T, ids ...string) {
	t.Helper()
	path := filepath.Join(appDataDirectory(), "muses.db")
	if err := ensureLibraryDatabase(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, id := range ids {
		if _, err := db.Exec(`INSERT INTO songs(id,sourceId,sourceType,path,title,durationMs,durationSec,tagsVersion,missing)
 VALUES(?,'l','WEBDAV',?,?,4000,4,1,0)`, id, "https://nas.invalid/"+id+".wav", "测试曲目"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPlaybackSessionFileFiltersMissingAndRestoresLocal(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	if err := writePlaybackSessionFile(playbackSession{
		Original: []string{"z", "a", "0"}, Queue: []string{"a", "0", "z"}, SongID: "0",
		PositionMs: 123, ShuffleEnabled: true, RepeatMode: "one",
	}); err != nil {
		t.Fatal(err)
	}
	playback := newPlayback(nil)
	defer playback.finish()
	playback.restoreSession(ctx)
	if !playback.sessionRead || !slices.Equal(playback.queue, []string{"a", "z"}) ||
		!slices.Equal(playback.original, []string{"z", "a"}) || playback.current.SongID != "a" ||
		playback.current.PositionMs != 0 || !playback.current.ShuffleEnabled || playback.current.RepeatMode != "one" ||
		playback.current.Song == nil || playback.current.Song.Title != "alpha" {
		t.Fatalf("本地会话恢复不正确：%+v song=%+v", playback, playback.current.Song)
	}
	if playback.savedSession.SongID != "a" || playback.savedSession.PositionMs != 0 {
		t.Fatalf("归一化后的会话未记录：%+v", playback.savedSession)
	}
	if err := writePlaybackSessionFile(playbackSession{
		Original: []string{"z", "a"}, Queue: []string{"z", "a"}, SongID: "z",
		PositionMs: 123, RepeatMode: "all",
	}); err != nil {
		t.Fatal(err)
	}
	second := newPlayback(nil)
	defer second.finish()
	second.restoreSession(ctx)
	if second.current.SongID != "z" || second.current.PositionMs != 123 || second.current.DurationMs != 1500 ||
		!slices.Equal(second.queue, []string{"z", "a"}) {
		t.Fatalf("本地会话进度恢复不正确：%+v", second.current)
	}
}

func TestPlaybackSessionSaveWritesFileWithoutRpcForLocalQueue(t *testing.T) {
	testRoomLibrary(t)
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("本地队列不应请求 %s", r.URL.Path)
		return nil, nil
	})}
	playback := &windowsPlayback{
		sessionRead: true, original: []string{"a", "z"}, queue: []string{"z", "a"},
		current: state{SongID: "z", PositionMs: 500, ShuffleEnabled: true, RepeatMode: "one"},
	}
	playback.saveSession(t.Context())
	saved, ok, err := readPlaybackSessionFile()
	if err != nil || !ok || saved.SongID != "z" || saved.PositionMs != 500 || !saved.ShuffleEnabled ||
		saved.RepeatMode != "one" || !slices.Equal(saved.Original, []string{"a", "z"}) ||
		!slices.Equal(saved.Queue, []string{"z", "a"}) {
		t.Fatalf("会话文件不正确：%+v %v %v", saved, ok, err)
	}
}

func TestPlaybackSessionSaveSyncsOnlineQueueToService(t *testing.T) {
	testRoomLibrary(t)
	var saved playbackSession
	called := 0
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/player/session" || r.Method != http.MethodPost {
			t.Fatalf("意外请求 %s %s", r.Method, r.URL.Path)
		}
		called++
		if err := json.NewDecoder(r.Body).Decode(&saved); err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})}
	playback := &windowsPlayback{
		sessionRead: true, original: []string{"online:tx:1", "a"}, queue: []string{"online:tx:1", "a"},
		current: state{SongID: "online:tx:1", PositionMs: 10, RepeatMode: "all"},
	}
	playback.saveSession(t.Context())
	if called != 1 || saved.SongID != "online:tx:1" || saved.PositionMs != 10 || !slices.Equal(saved.Queue, []string{"online:tx:1", "a"}) {
		t.Fatal(called, saved)
	}
	if file, ok, err := readPlaybackSessionFile(); err != nil || !ok || file.SongID != saved.SongID {
		t.Fatal(file, ok, err)
	}
}

func TestPlaybackSessionRestoreUsesServiceForOnlineQueue(t *testing.T) {
	testRoomLibrary(t)
	if err := writePlaybackSessionFile(playbackSession{
		Original: []string{"online:tx:1", "a"}, Queue: []string{"online:tx:1", "a"},
		SongID: "online:tx:1", PositionMs: 10, RepeatMode: "all",
	}); err != nil {
		t.Fatal(err)
	}
	gets := 0
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/player/session":
			gets++
			data, _ := json.Marshal(playbackSession{
				Original: []string{"online:tx:1", "a"}, Queue: []string{"online:tx:1", "a"},
				SongID: "online:tx:1", PositionMs: 10, RepeatMode: "all",
			})
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
		case "/library/queue-track":
			data, _ := json.Marshal(song{ID: "online:tx:1", Title: "在线曲", DurationMs: 2000})
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
		default:
			t.Fatalf("意外请求 %s", r.URL.Path)
			return nil, nil
		}
	})}
	playback := newPlayback(nil)
	defer playback.finish()
	playback.restoreSession(t.Context())
	if gets != 1 || playback.current.SongID != "online:tx:1" || playback.current.PositionMs != 10 ||
		playback.current.Song == nil || playback.current.Song.Title != "在线曲" ||
		!slices.Equal(playback.queue, []string{"online:tx:1", "a"}) {
		t.Fatalf("在线会话回退不正确：%+v gets=%d", playback.current, gets)
	}
}
