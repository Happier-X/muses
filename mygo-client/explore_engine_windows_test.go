package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// 先运行 :engine-host:installDist，使用独立数据目录核对真实队列的序列化契约。
func TestExploreEngine(t *testing.T) {
	if os.Getenv("MUSES_ENGINE_TEST") != "1" {
		t.Skip("按需启动本地引擎")
	}
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("LOCALAPPDATA", dir)
	cfg, err := platformUpdateConfig(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	c := exploreCache{filepath.Join(filepath.Dir(cfg.LegacySettings), "explore-v1"), cfg.LegacySettings}
	c.save("charts", catalogSnapshot[catalogItem]{time.Now().UnixMilli(), []catalogItem{{ID: "7", Title: "本地目录"}}})
	charts, _, err := fetchChartCatalog(t.Context(), false)
	if err != nil || len(charts) != 1 || charts[0].Name != "本地目录" {
		t.Fatal(charts, err)
	}
	songs, err := wyTracks([]byte(`{"code":200,"result":{"tracks":[{"id":23,"name":"甲","ar":[{"name":"歌手"}],"dt":12345,"sq":{"size":1}},{"id":45,"name":"乙"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	c.save("tracks-7", catalogSnapshot[catalogSong]{time.Now().UnixMilli(), songs})
	java := filepath.Join(os.Getenv("JAVA_HOME"), "bin", "java.exe")
	cmd := exec.Command(java, "-Duser.home="+dir, "-cp", "../engine-host/build/install/engine-host/lib/*", "com.muses.player.engine.EngineHostKt")
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	for !engineReady(ctx) {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
	var page searchPage
	if err = fetchCollection(ctx, "7", false, &page); err != nil {
		t.Fatal(err)
	}
	if page.PageID == "" || len(page.Songs) != 2 || page.Songs[0].ID != "online:wy:23" || page.Songs[0].Title != "甲" || page.Songs[1].ID != "online:wy:45" {
		t.Fatalf("队列不符 %+v", page)
	}

	// 用宿主实际写出的 AndroidX 文件校验字段、默认值、在线引用及统计。
	id := page.Songs[0].ID
	post := func(path string, body any) {
		t.Helper()
		if err := call(ctx, path, body, &struct{}{}); err != nil {
			t.Fatal(path, err)
		}
	}
	post("/settings/playback", map[string]any{"key": "desktopFontSize", "value": 28})
	post("/settings/playback", map[string]any{"key": "miniLyrics", "value": true})
	post("/settings/playback", map[string]any{"key": "quality", "value": "flac"})
	var prefs playbackSettings
	if err := readPlaybackSettings(ctx, &prefs); err != nil || !prefs.MiniLyrics || prefs.DesktopFontSize != 28 || prefs.Quality != "flac" {
		t.Fatal(prefs, err)
	}
	if _, err = loadQueueTrack(ctx, id); err != nil {
		t.Fatal(err)
	}
	snapshot := playbackSession{Queue: []string{id}, SongID: id}
	if err := snapshot.captureOnline(ctx, playbackSession{}); err != nil || len(snapshot.OnlineSongs) != 1 || snapshot.OnlineSongs[0].Title != "甲" {
		t.Fatal(err, snapshot)
	}
	restoredTracks.set(snapshot.OnlineSongs)
	t.Cleanup(func() { restoredTracks.set(nil) })
	post("/library/history-record", map[string]string{"songId": id})
	post("/library/listen-time", map[string]int{"listenMs": 1777})
	_, entries, err := loadRecent(ctx, "")
	if err != nil || len(entries) != 1 || entries[0].Song.ID != id {
		t.Fatal(entries, err)
	}
	stats, err := loadStatistics(ctx, "")
	if err != nil || stats.TotalListenMS != 1777 || stats.TotalPlayCount != 1 || len(stats.TopSongs) != 1 || stats.TopSongs[0].SongID != id {
		t.Fatal(stats, err)
	}
	liked := true
	if _, err = requestFavorite(ctx, id, &liked); err != nil {
		t.Fatal(err)
	}
	saved, err := onlineFavorites(ctx)
	if err != nil || len(saved) != 1 || saved[0].ID != id || saved[0].DurationMs != 12345 {
		t.Fatal(saved, err)
	}
	liked = false
	if _, err = requestFavorite(ctx, id, &liked); err != nil {
		t.Fatal(err)
	}
	if saved, err = onlineFavorites(ctx); err != nil || len(saved) != 0 {
		t.Fatal(saved, err)
	}
}
