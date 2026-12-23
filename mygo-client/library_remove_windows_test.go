package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func prepareRemovableLocalSource(t *testing.T) (sourceID string, songIDs []string) {
	t.Helper()
	dir := t.TempDir()
	target, err := prepareLocal(t.Context(), "", dir)
	if err != nil {
		t.Fatal(err)
	}
	tracks := []scannedFile{
		{Path: filepath.Join(target.Root, "一.flac"), Title: "一", Album: "待删专辑", Tagged: true},
		{Path: filepath.Join(target.Root, "二.flac"), Title: "二", Album: "待删专辑", Tagged: true},
	}
	if _, err := commitLocal(t.Context(), target.ID, target.Root, true, tracks); err != nil {
		t.Fatal(err)
	}
	for _, track := range tracks {
		songIDs = append(songIDs, stableSongID(target.ID, track.Path))
	}
	return target.ID, songIDs
}

func TestRemoveLocalSourceDeletesSongsAndSource(t *testing.T) {
	db, _ := testRoomLibrary(t)
	sourceID, songIDs := prepareRemovableLocalSource(t)
	var requested []string
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/library/remove-history" {
			t.Fatalf("意外请求 %s", r.URL.Path)
		}
		var body struct {
			SongIDs []string `json:"songIds"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		requested = body.SongIDs
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"cleaned":true}`))}, nil
	})}
	removed, message, err := removeLocalSource(t.Context(), sourceID)
	if err != nil || message != "已移除音源" || len(removed) != len(songIDs) {
		t.Fatalf("移除结果不正确：%v %q %v", removed, message, err)
	}
	if len(requested) != len(songIDs) {
		t.Fatalf("历史清理请求不正确：%v", requested)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM songs WHERE sourceId=?", sourceID).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM sources WHERE id=?", sourceID).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM albums WHERE id='album:待删专辑'").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM songs").Scan(&count); err != nil || count != 4 {
		t.Fatal("夹具中的其它歌曲应保留", count, err)
	}
}

func TestRemoveLocalSourceReportsHistoryCleanupFailure(t *testing.T) {
	testRoomLibrary(t)
	sourceID, _ := prepareRemovableLocalSource(t)
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("引擎不可用")
	})}
	_, message, err := removeLocalSource(t.Context(), sourceID)
	if err != nil || message != "已移除音源，部分历史记录未能清理" {
		t.Fatal(message, err)
	}
}

func TestRemoveLocalSourceRejectsInvalidSource(t *testing.T) {
	testRoomLibrary(t)
	for _, id := range []string{"不存在", "w"} {
		if _, _, err := removeLocalSource(t.Context(), id); err == nil || err.Error() != "找不到音源，请刷新列表" {
			t.Fatalf("%s: %v", id, err)
		}
	}
}
