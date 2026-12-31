package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestSelectionPrecedence(t *testing.T) {
	fixed := newFavoriteIndex()
	target := song{ID: "target", Title: "回声", Artist: "甲（Artist）／乙"}
	saved := indexSelections([]savedFavorite{
		{ID: "old", Title: "回声", Artist: "乙 feat. Artist", Liked: true},
		{ID: "live", Title: "回声 (Live)", Artist: "乙 / 甲", Liked: true},
		{ID: "target", Title: "旧标题", Liked: false},
	})
	state, positions := saved.decision(fixed, target)
	if state.Liked || state.Fixed || !slices.Equal(positions, []int{0, 2}) {
		t.Fatal(state, positions)
	}
	fixed.add(song{ID: "local", Title: "回声", Artist: "乙、甲"})
	state, positions = saved.decision(fixed, target)
	if !state.Liked || !state.Fixed || positions != nil {
		t.Fatal(state, positions)
	}
	_, empty := saved.decision(fixed, song{ID: "new", Title: "未收藏"})
	if empty == nil || len(empty) != 0 {
		t.Fatal("新增收藏必须发送空数组")
	}
}

func TestFavoriteSelectionConflict(t *testing.T) {
	db, _ := testRoomLibrary(t)
	if _, err := db.Exec("UPDATE songs SET artist='甲' WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	delegate := local.Transport
	reads, writes := 0, 0
	local.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		var response any
		switch r.URL.Path {
		case favoriteSelectionPath:
			var req struct {
				SongID, Revision string
				Liked            *bool
				Replace          []int
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				return nil, err
			}
			if req.Liked == nil {
				reads++
				saved := []savedFavorite{{ID: "x", Title: "回声", Artist: "甲（Artist）", Liked: true}}
				if reads > 1 {
					saved = append([]savedFavorite{{ID: "other", Title: "新增", Liked: true}}, saved...)
				}
				response = favoriteSnapshot{Revision: fmt.Sprint(reads), Targets: []song{{ID: req.SongID, Title: "回声", Artist: "Artist"}}, Saved: saved}
			} else {
				writes++
				if *req.Liked || req.Revision != fmt.Sprint(reads) || !slices.Equal(req.Replace, []int{reads - 1}) {
					t.Fatalf("过期的收藏位置 %v", req)
				}
				response = map[string]bool{"committed": writes == 2}
			}
		default:
			return delegate.RoundTrip(r)
		}
		raw, err := json.Marshal(response)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw)))}, err
	})
	liked := false
	state, err := requestFavorite(t.Context(), "x2", &liked)
	if err != nil || state.Liked || reads != 2 || writes != 2 {
		t.Fatal(state, err, reads, writes)
	}
	state, err = requestFavorite(t.Context(), "a", &liked)
	if err != nil || !state.Fixed || !state.Liked || writes != 2 {
		t.Fatal(state, err, writes)
	}
}

func TestDownloadFavoriteCandidates(t *testing.T) {
	db, _ := testRoomLibrary(t)
	if _, err := db.Exec("UPDATE songs SET artist='甲' WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	delegate := local.Transport
	body := `{"tasks":[{"id":"task"}],"favoriteCandidates":[
		{"id":"online1","title":"Alpha","artist":"甲"},
		{"id":"online2","title":"回声","artist":"甲（Artist）／乙"},
		{"id":"online3","title":"回声","artist":"乙 feat. Artist"},
		{"id":"online4","title":"回声 (Live)","artist":"甲／乙"},
		{"id":"0","title":"失效"}]}`
	local.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != downloadsPath {
			return delegate.RoundTrip(r)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	check := func(want int) {
		t.Helper()
		queue, err := loadDownloadQueue(t.Context())
		if err != nil || queue.MissingFavorites != want || len(queue.Tasks) != 1 || queue.Tasks[0].ID != "task" {
			t.Fatalf("未入库应为 %d，实际 %+v，错误 %v", want, queue, err)
		}
	}
	check(3)
	body = `{"tasks":[{"id":"task"}]}`
	check(1)
	writePersonal(t, map[string]any{"favorite_songs_v1": `[{"liked":true,"track":{"id":"online1","title":"Alpha","artist":"甲","reference":"muslx://wy/e30"}},{"liked":true,"track":{"id":"online2","title":"回声","artist":"甲（Artist）／乙","reference":"muslx://wy/e30"}},{"liked":true,"track":{"id":"online3","title":"回声","artist":"乙 feat. Artist","reference":"muslx://wy/e30"}},{"liked":true,"track":{"id":"online4","title":"回声 (Live)","artist":"甲／乙","reference":"muslx://wy/e30"}},{"liked":true,"track":{"id":"0","title":"失效","reference":"muslx://wy/e30"}}]`})
	check(3)
	if _, err := db.Exec("UPDATE songs SET missing=0 WHERE id='0'"); err != nil {
		t.Fatal(err)
	}
	check(2)
	if _, err := db.Exec("PRAGMA user_version=1"); err != nil {
		t.Fatal(err)
	}
	check(-1)
	body = `{"tasks":[{"id":"task"}],"favoriteCandidates":[]}`
	check(0)
	body = `{"tasks":[{"id":"task"}],"missingFavorites":7}`
	check(7)
}

func TestFavoriteDisplayWithoutEngine(t *testing.T) {
	db, _ := testRoomLibrary(t)
	if _, err := db.Exec("UPDATE songs SET artist='甲' WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(os.Getenv("LOCALAPPDATA"), "Muses", "engine.json")); err != nil {
		t.Fatal(err)
	}
	withoutEngine(t)
	ctx := t.Context()
	tracks := []savedOnlineSong{
		{ID: "online:fixed", Title: "ALPHA", Artist: "甲", Path: "muslx://wy/YQ"},
		{ID: "online:x2", Title: "回声", Artist: "Artist", Path: "muslx://wy/Yg", CoverURI: "https://example.invalid/catalog"},
		{ID: "online:missing", Title: "失效", Artist: "甲", Path: "muslx://wy/Yw"},
	}
	currentCatalog.mu.Lock()
	previous := currentCatalog.pages
	currentCatalog.pages = []catalogPage{{id: "page", batches: [][]savedOnlineSong{tracks}}}
	currentCatalog.mu.Unlock()
	t.Cleanup(func() {
		currentCatalog.mu.Lock()
		currentCatalog.pages = previous
		currentCatalog.mu.Unlock()
		restoredTracks.set(nil)
	})
	records := []map[string]any{{"liked": true, "track": map[string]string{"id": "online:x", "title": "回声", "artist": "甲（Artist）", "reference": "muslx://wy/YQ"}}}
	save := func() {
		raw, err := json.Marshal(records)
		if err != nil {
			t.Fatal(err)
		}
		writePersonal(t, map[string]any{"favorite_songs_v1": string(raw)})
	}
	save()
	index, err := readOnlineFavorites(ctx, nil)
	if err != nil || !index.liked(tracks[0].track()) || !index.liked(tracks[1].track()) || index.liked(tracks[2].track()) {
		t.Fatal("本地曲目和跨音源收藏匹配异常", err)
	}
	state, err := requestFavorite(ctx, "online:x2", nil)
	if err != nil || state.Fixed || !state.Liked {
		t.Fatal(state, err)
	}
	state, err = requestFavorite(ctx, "online:fixed", nil)
	if err != nil || !state.Fixed || !state.Liked {
		t.Fatal(state, err)
	}
	records = append(records, map[string]any{"liked": false, "track": map[string]string{"id": "online:x2", "title": "回声", "artist": "Artist", "reference": "muslx://wy/Yg"}})
	save()
	fixed := index.fixed
	index, err = readOnlineFavorites(ctx, fixed)
	if err != nil || index.fixed != fixed || !index.liked(tracks[0].track()) || index.liked(tracks[1].track()) {
		t.Fatal("取消收藏后匹配异常", err)
	}
	if _, uri := resolveCover(ctx, "online:x2"); uri != tracks[1].CoverURI {
		t.Fatal(uri)
	}
	restored := tracks[1]
	restored.Title = "恢复曲目"
	restored.CoverURI = "https://example.invalid/restored"
	restoredTracks.set([]savedOnlineSong{restored})
	queue, err := loadQueueTracks(ctx, []string{"online:x2", "online:fixed", "a"})
	if err != nil || len(queue) != 3 || queue[restored.ID].Title != restored.Title {
		t.Fatal(queue, err)
	}
	if _, uri := resolveCover(ctx, restored.ID); uri != restored.CoverURI {
		t.Fatal(uri)
	}
	state, err = requestFavorite(ctx, restored.ID, nil)
	if err != nil || state.Liked {
		t.Fatal(state, err)
	}
	if len(restoredTracks.lookup([]string{restored.ID})) != 1 {
		t.Fatal("展示时丢失了待登记的曲目")
	}
	writePersonal(t, map[string]any{"favorite_songs_v1": "{"})
	if _, err := readOnlineFavorites(ctx, nil); err == nil {
		t.Fatal("损坏的收藏不应被当作空列表")
	}
}

func TestLoadQueueTracksKeepsLocalOnOnlineFailure(t *testing.T) {
	testRoomLibrary(t)
	withoutEngine(t)
	local.Transport = roundTrip(func(*http.Request) (*http.Response, error) { return nil, windows.WSAECONNREFUSED })
	writePersonal(t, map[string]any{"favorite_songs_v1": "{"})
	queue, err := loadQueueTracks(t.Context(), []string{"a", "online:unavailable"})
	if err == nil || len(queue) != 1 || queue["a"].Title != "alpha" {
		t.Fatalf("在线补查失败应同时返回错误和已读取的本地歌曲，得到 %v，错误 %v", queue, err)
	}
}

func TestDisplayStaleHandshakeDoesNotRestartEngine(t *testing.T) {
	testRoomLibrary(t)
	withoutEngine(t)
	local.Transport = roundTrip(func(*http.Request) (*http.Response, error) { return nil, windows.WSAECONNREFUSED })
	writePersonal(t, map[string]any{"favorite_songs_v1": `[{"liked":true,"track":{"id":"online:stored","title":"收藏","reference":"muslx://wy/YQ","coverUri":"https://example.invalid/saved"}}]`})
	queue, err := loadQueueTracks(t.Context(), []string{"online:stored", "a"})
	if err != nil || len(queue) != 2 || queue["online:stored"].Title != "收藏" {
		t.Fatal(queue, err)
	}
	if _, uri := resolveCover(t.Context(), "online:stored"); uri != "https://example.invalid/saved" {
		t.Fatal(uri)
	}
}
