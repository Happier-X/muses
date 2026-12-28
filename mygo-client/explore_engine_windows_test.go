package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"muses/mygo-client/internal/preferences"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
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
	// 升级前中断的任务必须通过真实引擎迁入独立文件，不得自动开始传输。
	const legacyQueue = `[{"id":"pre-upgrade","status":"DOWNLOADING","track":{"id":"online:wy:before","sourceId":"online","reference":"muslx://wy/e30","title":"升级前"},"downloadedBytes":123,"totalBytes":456,"resumeValidator":"checkpoint"}]`
	writePersonal(t, map[string]any{"download_queue_v1": legacyQueue})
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
	migrated, err := readLiveDownloads(ctx)
	if err != nil || len(migrated.Tasks) != 1 || migrated.Tasks[0].Status != "PAUSED" || migrated.Tasks[0].Active || migrated.Tasks[0].Bytes != 123 || migrated.Tasks[0].TotalBytes != 456 {
		t.Fatal("旧队列恢复失败", migrated, err)
	}
	if raw, err := os.ReadFile(downloadQueuePath()); err != nil || !strings.Contains(string(raw), "checkpoint") {
		t.Fatal("丢失续传标记", err)
	}
	if _, err := changeDownload(ctx, "remove", "pre-upgrade", ""); err != nil {
		t.Fatal(err)
	}
	if old, err := preferences.Load(cfg.LegacySettings, "download_queue_v1"); err != nil || old.String("download_queue_v1") != legacyQueue {
		t.Fatal("迁移不应修改旧队列", err)
	}
	coverServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("cover"))
	}))
	defer coverServer.Close()
	extra := songs[0]
	extra.SongID = "900"
	extra.CoverURL = coverServer.URL
	if _, err := registerCatalog(ctx, "wy", "", []catalogSong{extra}); err != nil {
		t.Fatal(err)
	}
	cover, err := loadCover(ctx, "online:wy:900")
	if err != nil || string(cover) != "cover" {
		t.Fatal("读取在线目录封面失败", err, string(cover))
	}
	var downloadPrefs downloadPreferences
	if err := updateDownloadPreferences(ctx, "quality", "flac", &downloadPrefs); err != nil || downloadPrefs.Quality != "flac" || downloadPrefs.Target != "DEVICE::" {
		t.Fatalf("下载设置写入后读取失败 %+v %v", downloadPrefs, err)
	}
	if err := call(ctx, "/library/download-enqueue", map[string]string{"songId": "online:wy:900"}, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	downloads, err := loadDownloadQueue(ctx)
	if err != nil || len(downloads.Tasks) != 1 || downloads.Tasks[0].SongID != "online:wy:900" || downloads.Tasks[0].Status != "WAITING" || downloads.Tasks[0].QualityKey != "flac" {
		t.Fatalf("读取宿主写入的下载队列失败 %+v %v", downloads.Tasks, err)
	}
	taskID := downloads.Tasks[0].ID
	if raw, err := os.ReadFile(downloadQueuePath()); err != nil || !strings.Contains(string(raw), taskID) {
		t.Fatal("下载任务未写入独立队列", err)
	}
	if old, err := preferences.Load(cfg.LegacySettings, "download_queue_v1"); err != nil || strings.Contains(old.String("download_queue_v1"), taskID) {
		t.Fatal("新任务不应写入旧偏好", err)
	}
	if uri, _ := resolveCover(ctx, "download:"+taskID); uri != extra.CoverURL {
		t.Fatal("下载封面未读取独立队列", uri)
	}
	liveQueue, err := readLiveDownloads(ctx)
	if err != nil || liveQueue.ScheduledScrapeIDs == nil {
		t.Fatal("下载批次协议未启用", err)
	}
	if _, err := changeDownload(ctx, "retryUploads", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := changeDownload(ctx, "startBatch", "", `{"`+taskID+`":"PENDING_UPLOAD"}`); err != nil {
		t.Fatal(err)
	}
	liveQueue, err = readLiveDownloads(ctx)
	if err != nil || len(liveQueue.Tasks) != 1 || liveQueue.Tasks[0].Active || liveQueue.Tasks[0].Status != "WAITING" {
		t.Fatal(liveQueue, err)
	}
	changeTask := func(action, value string) downloadQueue {
		t.Helper()
		if _, err := changeDownload(ctx, action, taskID, value); err != nil {
			t.Fatal(action, err)
		}
		current, err := loadDownloadQueue(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return current
	}
	if q := changeTask("quality", "320k"); len(q.Tasks) != 1 || q.Tasks[0].QualityKey != "320k" {
		t.Fatal(q.Tasks)
	}
	if q := changeTask("target", "DEVICE::"); len(q.Tasks) != 1 || q.Tasks[0].TargetKey != "DEVICE::" {
		t.Fatal(q.Tasks)
	}
	// 模拟下载已完成但文件丢失，重新添加应原位替换且使用新编号。
	var completed []map[string]json.RawMessage
	if err := json.Unmarshal(queueBytes(t), &completed); err != nil || len(completed) != 1 {
		t.Fatal(err)
	}
	completed[0]["status"] = json.RawMessage(`"COMPLETED"`)
	if err := writePlayerFile(downloadQueuePath(), completed); err != nil {
		t.Fatal(err)
	}
	if err := call(ctx, "/library/download-enqueue", map[string]string{"songId": "online:wy:900"}, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	replaced, err := loadDownloadQueue(ctx)
	if err != nil || len(replaced.Tasks) != 1 || replaced.Tasks[0].ID == taskID || replaced.Tasks[0].Status != "WAITING" || replaced.Tasks[0].QualityKey != "flac" {
		t.Fatal("重新入队失败", replaced.Tasks, err)
	}
	taskID = replaced.Tasks[0].ID
	if q := changeTask("remove", ""); len(q.Tasks) != 0 {
		t.Fatal(q.Tasks)
	}
	checkCachedDownloadDuration(t, ctx)
	providers := catalogPlatforms()
	if len(providers) != 5 {
		t.Fatal(providers)
	}
	for i, id := range []string{"kw", "tx", "wy", "kg", "mg"} {
		if providers[i].ID != id || providers[i].Name == "" {
			t.Fatal(providers)
		}
	}
	if _, err := publishSearchPage(ctx, providerRequest{Platform: "wy", AppendTo: "expired"}, providerPage{Songs: []catalogSong{}}); err == nil || !strings.Contains(err.Error(), "搜索结果已失效") {
		t.Fatal("失效的翻页引用未被拒绝", err)
	}
	first, err := publishSearchPage(ctx, providerRequest{Platform: "wy"}, providerPage{Songs: songs[:1]})
	if err != nil || first.PageID == "" {
		t.Fatal(first, err)
	}
	if _, err := publishSearchPage(ctx, providerRequest{Platform: "tx", AppendTo: first.PageID}, providerPage{Songs: []catalogSong{}}); err == nil {
		t.Fatal("跨平台翻页未被拒绝")
	}
	second, err := publishSearchPage(ctx, providerRequest{Platform: "wy", AppendTo: first.PageID}, providerPage{Songs: songs})
	if err != nil || second.PageID == first.PageID {
		t.Fatal(second, err)
	}
	for pageID, want := range map[string]int{first.PageID: 1, second.PageID: 2} {
		result, err := desktopPlaybackQueue(ctx, map[string]string{"scope": "search", "pageId": pageID, "songId": "online:wy:23"})
		if err != nil || len(result.Queue) != want {
			t.Fatal(result, err)
		}
	}
	var page searchPage
	if err = fetchCollection(ctx, "7", false, &page); err != nil {
		t.Fatal(err)
	}
	if page.PageID == "" || len(page.Songs) != 2 || page.Songs[0].ID != "online:wy:23" || page.Songs[0].Title != "甲" || page.Songs[0].QualityLabel != "SQ" || page.Songs[1].ID != "online:wy:45" {
		t.Fatalf("队列不符 %+v", page)
	}

	// 用宿主实际写出的 AndroidX 文件校验字段、默认值、在线引用及统计。
	id := page.Songs[0].ID
	queue, err := desktopPlaybackQueue(ctx, map[string]string{"scope": "search", "pageId": page.PageID, "songId": id})
	if err != nil || len(queue.Queue) != 2 || queue.Queue[0] != id || queue.Queue[1] != page.Songs[1].ID {
		t.Fatal(queue, err)
	}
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
	entry, err := historyEntryFor(ctx, id)
	if err != nil || entry.OnlineTrack == nil {
		t.Fatal(entry, err)
	}
	if err = recordListening(ctx, &entry, 1777, time.Now()); err != nil {
		t.Fatal(err)
	}
	_, entries, err := loadRecent(ctx, "")
	if err != nil || len(entries) != 1 || entries[0].Song.ID != id {
		t.Fatal(entries, err)
	}
	stats, err := loadStatistics(ctx, "")
	if err != nil || stats.TotalListenMS != 1777 || stats.TotalPlayCount != 1 || len(stats.TopSongs) != 1 || stats.TopSongs[0].SongID != id {
		t.Fatal(stats, err)
	}
	// 放入一首不在引擎内存中的在线曲目，由 Go 组装队列并清理过期记录，同时继续写入播放时长。
	const freshID = "online:wy:908"
	if err := updateListening(ctx, func(data preferences.Snapshot) error {
		data["recent_plays"] = `{"version":"1","entries":[{"songId":"online:wy:908","title":"同步曲","subtitle":"","playedAt":"` + strconv.FormatInt(time.Now().UnixMilli(), 10) + `","onlineTrack":{"sourceId":"online","path":"muslx://wy/e30?src=online"}},{"songId":"expired","title":"旧记录","subtitle":"","playedAt":"1"}]}`
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for range 8 {
			if err := recordListening(ctx, nil, 10, time.Now()); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	restored, err := desktopPlaybackQueue(ctx, map[string]any{"scope": "history", "songId": freshID, "songIds": []string{freshID}})
	if err != nil || len(restored.Queue) != 1 || restored.Queue[0] != freshID {
		t.Fatal(restored, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if data, err := readListening(ctx, ""); err != nil || strings.Contains(data.String("recent_plays"), "expired") {
		t.Fatal(data, err)
	}
	if stats, err := loadStatistics(ctx, ""); err != nil || stats.TotalListenMS != 1857 {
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
	// 用无效引用验证收藏恢复、执行和失败回写，全程不访问音源。
	const resumeID = "favorite-resume"
	if err := writePlayerFile(downloadQueuePath(), []any{map[string]any{
		"id": resumeID, "status": "PAUSED", "track": map[string]string{"id": id, "title": "测试", "sourceId": "online", "reference": "invalid"},
	}}); err != nil {
		t.Fatal(err)
	}
	batchRequest := func(want int) {
		t.Helper()
		raw, _ := json.Marshal(favoriteBatch{Queue: []string{resumeID}, Selected: []string{id}, Add: []string{}, Remove: []string{}, Resume: map[string]string{resumeID: "PAUSED"}})
		var reply struct{ Started *int }
		if err := call(ctx, downloadsPath, map[string]string{"action": "favoriteBatch", "value": string(raw)}, &reply); err != nil || reply.Started == nil || *reply.Started != want {
			t.Fatal("收藏恢复数量异常", reply, err)
		}
	}
	batchRequest(1)
	for {
		var rows []map[string]any
		if err := json.Unmarshal(queueBytes(t), &rows); err != nil || len(rows) != 1 {
			t.Fatal(rows, err)
		}
		if rows[0]["status"] == "FAILED" {
			if rows[0]["failureStage"] != "PREPARING" {
				t.Fatal(rows)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(rows, ctx.Err())
		case <-time.After(25 * time.Millisecond):
		}
	}
	liked = false
	if _, err = requestFavorite(ctx, id, &liked); err != nil {
		t.Fatal(err)
	}
	if saved, err = onlineFavorites(ctx); err != nil || len(saved) != 0 {
		t.Fatal(saved, err)
	}
	batchRequest(-1)
	if _, err := changeDownload(ctx, "remove", resumeID, ""); err != nil {
		t.Fatal(err)
	}
	if err := call(ctx, singleReviewPath, map[string]string{"action": "open"}, &struct{}{}); err == nil || !strings.Contains(err.Error(), "HTTP 400") || !strings.Contains(err.Error(), "缺少曲目编号") {
		t.Fatalf("无效审核请求未正确拒绝 %v", err)
	}
	var batch scrapeSnapshot
	if err := call(ctx, scrapePath, nil, &batch); err != nil || batch.Stage != "queue" || batch.QueueIDs == nil {
		t.Fatalf("刮削队列读取失败 %+v %v", batch, err)
	}
	var live scrapeHistory
	if err := call(ctx, scrapePath, map[string]string{"action": "history"}, &live); err != nil || live.Restoring || live.Batches != nil {
		t.Fatal(live, err)
	}
	if batches, err := readScrapeBatches(ctx); err != nil || len(batches) != 0 {
		t.Fatal(batches, err)
	}
	checkLxEngine(t, ctx)
	checkEngineSync(t, ctx)
	checkRecommendations(t, ctx, desktopPlaybackQueue)
	checkEngineDavSource(t, ctx)
}

// 即使音频完整性摘要匹配，也要在保存前拒绝只有 30 秒的缓存分片。
func checkCachedDownloadDuration(t *testing.T, ctx context.Context) {
	t.Helper()
	const id = "short-cache"
	dir := filepath.Join(transferDirectory(), id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := append(flacHeader(30), 0xff, 0xf8)
	binary.BigEndian.PutUint64(data[18:], 44100<<44|15<<36|30*44100)
	part := filepath.Join(dir, "cached.part")
	if err := os.WriteFile(part, data, 0600); err != nil {
		t.Fatal(err)
	}
	row := map[string]any{"id": id, "status": "PAUSED", "localAudioPath": part, "localAudioHash": fmt.Sprintf("%x", sha256.Sum256(data)),
		"track": map[string]any{"id": "online:wy:short", "sourceId": "online", "title": "分片", "reference": "invalid", "durationMs": 120000}}
	if err := writePlayerFile(downloadQueuePath(), []any{row}); err != nil {
		t.Fatal(err)
	}
	if _, err := changeDownload(ctx, "startBatch", "", `{"short-cache":"PAUSED"}`); err != nil {
		t.Fatal(err)
	}
	for {
		var rows []map[string]any
		if err := json.Unmarshal(queueBytes(t), &rows); err != nil || len(rows) != 1 {
			t.Fatal(rows, err)
		}
		if status := rows[0]["status"]; status == "FAILED" || status == "COMPLETED" {
			if status != "FAILED" || !strings.Contains(fmt.Sprint(rows[0]["error"]), "试听或截短") {
				t.Fatal(rows)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err(), rows)
		case <-time.After(25 * time.Millisecond):
		}
	}
	if _, err := changeDownload(ctx, "remove", id, ""); err != nil {
		t.Fatal(err)
	}
}
