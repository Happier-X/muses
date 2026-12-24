package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"muses/mygo-client/internal/preferences"
)

func TestSyncCaptureLocalOnly(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	ctx := t.Context()
	writePersonal(t, map[string]any{
		"recent_plays":           `{"entries":[{"songId":"old","title":"旧","playedAt":"1"},{"songId":"a","title":"曲目","playedAt":"4102444800000","onlineTrack":{"sourceId":"online","path":"muslx://wy/e30?src=online"}}]}`,
		"play_stats":             `{"totalListenMs":"300","totalPlayCount":"3","days":{"2026-01-01":{"listenMs":"300","playCount":"3"}},"songs":{"a":{"title":"曲目","playCount":"3"}}}`,
		"sync_remote_play_stats": `{"other":{"totalListenMs":1000,"totalPlayCount":20}}`,
		"download_quality":       "flac", "webdav_sync_baseline_test": `{"version":1,"deviceId":"example"}`, "private": "secret",
	})
	dir, err := lxDirectory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"official.js": "不应上传", "official.bundled": "", "user.js": "自定义", "user.disabled": "", "user.url": "https://example.org/source"} {
		if err = os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	store := syncLocalStore{}
	data, err := store.capture(ctx, "test", webdavSyncSelection{true, true, true, true})
	if err != nil {
		t.Fatal(err)
	}
	if data.Baseline == nil || data.Baseline.DeviceID != "example" || len(data.Preferences) != 1 || data.Preferences["download_quality"] != "flac" {
		t.Fatal(data)
	}
	if len(data.History) != 1 || data.History[0].SongID != "a" || data.History[0].OnlineTrack == nil {
		t.Fatal(data.History)
	}
	if data.Stats.TotalListenMs != 300 || data.Stats.TotalPlayCount != 3 || data.Stats.Days["2026-01-01"].ListenMs != 300 || data.Stats.Songs["a"].PlayCount != 3 {
		t.Fatal(data.Stats)
	}
	if s := data.Scripts["user"]; len(data.Scripts) != 1 || s.Source != "自定义" || s.Enabled || strValue(s.SourceURL) != "https://example.org/source" {
		t.Fatal(data.Scripts)
	}
	only, err := store.capture(ctx, "other", webdavSyncSelection{Preferences: true})
	if err != nil || only.Baseline != nil || len(only.History) != 0 || len(only.Scripts) != 0 || !only.Stats.empty() {
		t.Fatal(only, err)
	}
}

func TestSyncConcurrentListening(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	ctx := t.Context()
	now := time.Now()
	if err := recordListening(ctx, &listeningEntry{SongID: "same", Title: "本机新记录"}, 500, now); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		patch := map[string]any{
			"selection": webdavSyncSelection{History: true, Stats: true, Preferences: true},
			"restore":   syncStats{TotalListenMs: 999},
			"remote":    map[string]syncStats{"remote": {TotalListenMs: 200, TotalPlayCount: 1}},
			"history": []syncHistory{
				{SongID: "same", Title: "同步旧记录", PlayedAt: now.Add(-time.Hour).UnixMilli()},
				{SongID: "other", Title: "同步记录", PlayedAt: now.Add(-time.Minute).UnixMilli(), OnlineTrack: &syncOnline{SourceID: "online", Path: "muslx://wy/e30?src=online"}},
			},
		}
		if err := applySyncListening(ctx, patch); err != nil {
			t.Fatal(err)
		}
		if patch["selection"] != (webdavSyncSelection{Preferences: true}) || patch["remote"] != nil || patch["history"] != nil || patch["restore"] != nil {
			t.Fatal(patch)
		}
	}
	stats, err := loadStatistics(ctx, "")
	if err != nil || stats.TotalListenMS != 700 || stats.TotalPlayCount != 2 {
		t.Fatal(stats, err)
	}
	_, entries, err := loadRecent(ctx, "")
	if err != nil || len(entries) != 2 || entries[0].Song.Title != "本机新记录" {
		t.Fatal(entries, err)
	}
	raw, err := listeningCallback(ctx, catalogCommand{Op: "listeningHistory", IDs: []string{"other"}})
	var rows []syncHistory
	if err != nil || json.Unmarshal(raw, &rows) != nil || len(rows) != 1 || rows[0].OnlineTrack == nil {
		t.Fatal(string(raw), err)
	}
}

func TestSyncCorruptInput(t *testing.T) {
	var data syncCapture
	p := preferences.Snapshot{"play_stats": "{", "recent_plays": "["}
	if err := data.captureListening(p, webdavSyncSelection{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, sel := range []webdavSyncSelection{{History: true}, {Stats: true}} {
		if err := data.captureListening(p, sel, time.Now()); err == nil {
			t.Fatal("损坏的数据不应写入远端")
		}
	}
}

func TestSyncRestoreEmptyDevice(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	patch := map[string]any{"selection": webdavSyncSelection{Stats: true}, "restore": syncStats{TotalListenMs: 300}, "remote": map[string]syncStats{}}
	if err := applySyncListening(t.Context(), patch); err != nil {
		t.Fatal(err)
	}
	stats, err := loadStatistics(t.Context(), "")
	if err != nil || stats.TotalListenMS != 300 {
		t.Fatal(stats, err)
	}
}
