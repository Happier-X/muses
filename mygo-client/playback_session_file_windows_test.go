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
 VALUES(?,'l','ONLINE',?,?,4000,4,1,0)`, id, "https://nas.invalid/"+id+".wav", "测试曲目"); err != nil {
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

func TestPlaybackSessionOnlineRoundTrip(t *testing.T) {
	testRoomLibrary(t)
	old := local
	t.Cleanup(func() { local = old; restoredTracks.set(nil) })
	const id = "online:tx:1"
	track := savedOnlineSong{ID: id, SourceID: "online", Path: "muslx://tx/e30?src=online", Title: "在线曲", DurationMS: 2000}
	gets, registers := 0, 0
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		raw := "{}"
		if r.URL.Path == "/player/online-tracks" && r.Method == "POST" {
			var body struct {
				SongIDs []string
				Restore []savedOnlineSong
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if len(body.Restore) > 0 {
				if !slices.Equal(body.Restore, []savedOnlineSong{track}) {
					t.Fatal(body)
				}
				registers++
			} else {
				if !slices.Equal(body.SongIDs, []string{id}) {
					t.Fatal(body)
				}
				gets++
				b, _ := json.Marshal(map[string]any{"songs": []savedOnlineSong{track}})
				raw = string(b)
			}
		} else if r.URL.Path != "/health" {
			t.Fatalf("意外请求 %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})}
	p := &windowsPlayback{sessionRead: true, original: []string{id, "a"}, queue: []string{id, "a"}, current: state{SongID: id, PositionMs: 10, RepeatMode: "all"}}
	p.saveSession(t.Context())
	p.current.PositionMs = 100
	p.saveSession(t.Context())
	playback := newPlayback(nil)
	defer playback.finish()
	playback.restoreSession(t.Context())
	if gets != 1 || registers != 0 || playback.current.SongID != id || playback.current.PositionMs != 100 || playback.current.Song == nil || playback.current.Song.Title != "在线曲" || !slices.Equal(playback.queue, []string{id, "a"}) {
		t.Fatal(gets, registers, playback.current)
	}
	for range 2 {
		if err := call(t.Context(), "/health", nil, &struct{}{}); err != nil {
			t.Fatal(err)
		}
	}
	if registers != 1 {
		t.Fatal(registers)
	}
}
func TestSnapshotQueueIDs(t *testing.T) {
	live := []string{"a", "b"}
	first := snapshotQueueIDs(live, nil)
	again := snapshotQueueIDs(live, first)
	if &again[0] != &first[0] {
		t.Fatal("仅更新播放进度时应复用队列快照")
	}
	live[0], live[1] = live[1], live[0]
	next := snapshotQueueIDs(live, first)
	live[0] = "c"
	if !slices.Equal(first, []string{"a", "b"}) || !slices.Equal(next, []string{"b", "a"}) {
		t.Fatal("重新排序和后续编辑不应修改已发布的队列", first, next)
	}
}

func TestImportOldOnlineReferences(t *testing.T) {
	testRoomLibrary(t)
	writePersonal(t, map[string]any{
		"playback_snapshot": `{"onlineSongs":[{"id":"online:wy:1","title":"快照","path":"muslx://wy/e30"}]}`,
		"recent_plays":      `{"entries":[{"songId":"online:wy:2","title":"历史","playedAt":"4102444800000","onlineTrack":{"path":"muslx://wy/e30"}},{"songId":"online:wy:3","playedAt":"1","onlineTrack":{"path":"muslx://wy/e30"}}]}`,
	})
	saved := playbackSession{Queue: []string{"online:wy:2", "online:wy:1", "online:wy:3", "a"}}
	if err := saved.importOnline(); err != nil {
		t.Fatal(err)
	}
	if len(saved.OnlineSongs) != 2 || saved.OnlineSongs[0].Title != "历史" || saved.OnlineSongs[1].Title != "快照" {
		t.Fatal(saved)
	}
}
