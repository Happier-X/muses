package main

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestFavoriteBatchMatchesLibraryAndQueue(t *testing.T) {
	index := newFavoriteIndex()
	index.add(song{ID: "local", Title: "已有", Artist: "歌手"})
	missing := missingFavorites(index, []song{
		{ID: "stored", Title: "已有", Artist: "歌手"},
		{ID: "new", Title: "同曲", Artist: "甲／乙"},
		{ID: "other", Title: "同曲", Artist: "乙 & 甲"},
		{ID: "busy", Title: "下载中", Artist: "甲"},
		{ID: "again", Title: "已删除", Artist: "乙"},
		{ID: "live", Title: "同曲 (Live)", Artist: "甲／乙"},
	})
	if len(missing) != 4 {
		t.Fatal(missing)
	}
	plan := planFavoriteDownloads(missing, []downloadTask{
		{ID: "resume", SongID: "platform", Title: "同曲", Artist: "乙、甲", Status: "PENDING_UPLOAD"},
		{ID: "old", SongID: "busy", Status: "COMPLETED"},
		{ID: "active", SongID: "busy", Status: "DOWNLOADING", Active: true},
		{ID: "replace", SongID: "again", Status: "COMPLETED"},
	})
	if !slices.Equal(plan.Add, []string{"again", "live"}) || !slices.Equal(plan.Remove, []string{"replace"}) || !maps.Equal(plan.Resume, map[string]string{"resume": "PENDING_UPLOAD"}) || !slices.Equal(plan.Selected, []string{"new", "again", "live"}) {
		t.Fatal(plan)
	}
}

func TestFavoriteBatchReloadsAfterQueueChange(t *testing.T) {
	testRoomLibrary(t)
	const favorites = `[{"liked":true,"track":{"id":"new","title":"收藏曲目","artist":"示例歌手","reference":"muslx://kw/e30","lyrics":"不要传输歌词"}}]`
	writePersonal(t, map[string]any{"favorite_songs_v1": favorites})
	previous := local
	t.Cleanup(func() { local = previous })
	posts := 0
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != downloadsPath {
			t.Fatal(r.URL.Path)
		}
		raw := `{"scheduledTaskIds":[],"scheduledScrapeIds":[]}`
		if r.Method == "POST" {
			posts++
			var body struct{ Action, Value string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			var batch favoriteBatch
			if body.Action != "favoriteBatch" || strings.Contains(body.Value, "muslx") || strings.Contains(body.Value, "歌词") || json.Unmarshal([]byte(body.Value), &batch) != nil {
				t.Fatal(body)
			}
			switch posts {
			case 1:
				if !slices.Equal(batch.Add, []string{"new"}) || len(batch.Queue) != 0 {
					t.Fatal(batch)
				}
				writePersonal(t, map[string]any{"favorite_songs_v1": favorites, "download_queue_v1": `[{"id":"task","status":"PAUSED","track":{"id":"new"}}]`})
				raw = `{"started":-1}`
			case 2:
				if len(batch.Add) != 0 || batch.Resume["task"] != "PAUSED" || !slices.Equal(batch.Queue, []string{"task"}) {
					t.Fatal(batch)
				}
				raw = `{"started":1}`
			default:
				t.Fatal("重复提交")
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})}
	q, err := changeDownload(t.Context(), "favorites", "", "")
	if err != nil || q.Message != "已开始下载 1 首喜欢的歌曲" || posts != 2 {
		t.Fatal(q, err, posts)
	}
}
