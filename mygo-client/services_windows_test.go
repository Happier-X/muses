package main

import (
	"context"
	"fmt"
	"io"
	"muses/mygo-client/internal/contract"
	meta "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/preferences"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDesktopDuplicateWhileQueueBusy(t *testing.T) {
	answer := make(chan bool, 1)
	q := &desktopQueue{duplicate: downloadDuplicate{ID: "song"}, answer: answer}
	// 模拟导出占用队列，弹窗查询和答复都应独立完成。
	q.Lock()
	defer q.Unlock()
	done := make(chan error, 1)
	ctx := t.Context()
	go func() {
		var prompt downloadDuplicate
		if err := q.change(ctx, downloadsPath, map[string]string{"action": "duplicate"}, &prompt); err != nil {
			done <- err
			return
		}
		args := map[string]string{"action": "confirm", "id": prompt.ID}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if err := q.change(cancelled, downloadsPath, args, nil); err != context.Canceled {
			done <- fmt.Errorf("已取消的确认请求返回 %v", err)
			return
		}
		args["action"] = "decline"
		done <- q.change(ctx, downloadsPath, args, nil)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("重复下载弹窗被队列操作阻塞")
	}
	select {
	case ok := <-answer:
		if ok {
			t.Fatal("已取消的请求误确认了下载")
		}
	default:
		t.Fatal("未收到拒绝下载的答复")
	}
}

func standaloneLibrary(t *testing.T) {
	t.Helper()
	testRoomLibrary(t)
	if err := os.Remove(filepath.Join(os.Getenv("LOCALAPPDATA"), "Muses", contract.EngineFile)); err != nil {
		t.Fatal(err)
	}
	withoutEngine(t)
}

func TestStandalonePlayback(t *testing.T) {
	standaloneLibrary(t)
	ctx := t.Context()
	if err := writePlaybackSetting(ctx, "quality", "flac"); err != nil {
		t.Fatal(err)
	}
	var settings playbackSettings
	if err := readPlaybackSettings(ctx, &settings); err != nil || settings.Quality != "flac" {
		t.Fatal(settings, err)
	}
	var prefs downloadPreferences
	if err := updateDownloadPreferences(ctx, "quality", "128k", &prefs); err != nil || prefs.Quality != "128k" {
		t.Fatal(prefs, err)
	}
	off := false
	if _, err := builtinLxStatus(ctx, &off); err != nil {
		t.Fatal(err)
	}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file" {
			w.Header().Set("Content-Type", "audio/ogg")
			fmt.Fprint(w, "OggS", strings.Repeat("x", 8192))
			return
		}
		if r.Method != "POST" || r.URL.Path != "/resolve" {
			t.Error(r.Method, r.URL.Path)
		}
		fmt.Fprintf(w, `{"url":"%s/file"}`, server.URL)
	}))
	defer server.Close()
	script := fmt.Sprintf(`lx.on("request",({action,info})=>{
 if(action==="lyric")return {lyric:"[00:01.00]测试",tlyric:"[00:01.00]译文"};
 if(info.type!=="flac"||info.musicInfo.id!==7)throw Error("参数异常")
 return new Promise((resolve,reject)=>lx.request(%q,{method:"POST",form:{q:"假数据"}},(err,res,body)=>err?reject(err):resolve(body)));
 });
 lx.send("inited",{sources:{kw:{actions:["musicUrl","lyric"],qualitys:["flac"]}}});`, server.URL+"/resolve")
	draft, err := validateLxScript(ctx, script, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = changeLxScript(ctx, "/sources/lx-import", map[string]any{"token": draft.Token, "name": "测试"}, &lxChangeResult{}); err != nil {
		t.Fatal(err)
	}
	track := savedOnlineSong{ID: "online:standalone:7", SourceID: "online", Path: meta.TrackURI("kw", `{"id":7}`, "online", ""), Title: "独立测试"}
	if err = call(ctx, "/player/online-tracks", map[string]any{"restore": []savedOnlineSong{track}}, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	source, err := loadPlaybackSource(ctx, track.ID)
	if err != nil || source.Location.URL != server.URL+"/file" {
		t.Fatal(source, err)
	}
	var doc lyrics
	if err = loadLyricDocument(ctx, track.ID, &doc); err != nil || len(doc.Lines) != 1 || doc.Lines[0].Translation != "译文" {
		t.Fatal(doc, err)
	}
	dir := t.TempDir()
	if err = updateDownloadPreferences(ctx, "directory", dir, &prefs); err != nil {
		t.Fatal(err)
	}
	if err = updateDownloadPreferences(ctx, "quality", "flac", &prefs); err != nil {
		t.Fatal(err)
	}
	if err = call(ctx, "/library/download-enqueue", map[string]string{"songId": track.ID}, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	if _, err = changeDownload(ctx, "start", "", ""); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); ; {
		live, err := downloadView(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(live.ScheduledTaskIDs) == 0 || time.Now().After(end) {
			break
		}
		time.Sleep(time.Millisecond * 30)
	}
	tasks, err := desktopTasks(ctx)
	if err != nil || len(tasks) != 1 || tasks[0].Status != "COMPLETED" {
		if len(tasks) > 0 && tasks[0].Error != nil {
			t.Error(*tasks[0].Error)
		}
		t.Fatal(tasks, err)
	}
	if tasks[0].SavedLocation == nil || filepath.Dir(*tasks[0].SavedLocation) != dir {
		t.Fatal(tasks)
	}
	liked := true
	if f, err := requestFavorite(ctx, track.ID, &liked); err != nil || !f.Liked {
		t.Fatal(f, err)
	}
	favs, err := onlineFavorites(ctx)
	if err != nil || !slices.ContainsFunc(favs, func(s song) bool { return s.ID == track.ID }) {
		t.Fatal(favs, err)
	}
	liked = false
	if f, err := requestFavorite(ctx, track.ID, &liked); err != nil || f.Liked {
		t.Fatal(f, err)
	}
}
func TestStandaloneCredentials(t *testing.T) {
	standaloneLibrary(t)
	ctx := t.Context()
	save := func(ctx context.Context, token, action, secret string) {
		if err := platformDavCredential(ctx, action, "test", token, secret); err != nil {
			t.Fatal(err)
		}
	}
	save(ctx, "1", "prepare", "")
	save(ctx, "1", "save", "旧口令")
	save(ctx, "1", "commit", "")
	save(ctx, "2", "prepare", "")
	save(ctx, "2", "save", "新口令")
	save(ctx, "2", "rollback", "")
	if secret, err := sourcePassword("test"); err != nil || string(secret) != "旧口令" {
		t.Fatal("凭据回滚失败", err)
	}
	c := syncConfig{"https://example.invalid/", "demo", "test"}
	cfg, err := writeSyncSettings(ctx, map[string]any{"action": "save", "config": c, "password": "同步密码"})
	if err != nil || cfg.Config != c || !devicePattern.MatchString(cfg.DeviceID) {
		t.Fatal(cfg, err)
	}
	if secret, err := syncSecret(ctx); err != nil || string(secret) != "同步密码" {
		t.Fatal("同步凭据不可用", err)
	}
	old, _ := preferences.Patch(nil, preferences.Snapshot{"a": "旧值", "b": true})
	next, err := preferences.Patch(old, preferences.Snapshot{"a": "新值", "b": nil})
	if err != nil || len(next) == 0 {
		t.Fatal(err)
	}
	if _, err := preferences.Patch([]byte{10, 100}, preferences.Snapshot{"k": "v"}); err == nil {
		t.Fatal("损坏的数据不应覆盖")
	}
}

func TestStandaloneRecovery(t *testing.T) {
	standaloneLibrary(t)
	raw := `[{"id":"task","track":{"id":"1","title":"测试"},"status":"DOWNLOADING","downloadedBytes":305,"future":"保留"},{"id":"web","track":{"id":"2","title":"上传"},"status":"UPLOADING","target":{"kind":"WEBDAV"},"localAudioPath":"cache"}]`
	writePersonal(t, map[string]any{"download_queue_v1": raw})
	live, err := readLiveDownloads(t.Context())
	if err != nil || len(live.Tasks) != 2 || live.Tasks[0].Active || live.Tasks[1].Status != "PENDING_UPLOAD" {
		t.Fatal(live, err)
	}
	b, err := os.ReadFile(downloadQueuePath())
	if err != nil || !strings.Contains(string(b), "保留") {
		t.Fatal(string(b), err)
	}
	if _, err = changeDownload(t.Context(), "remove", "task", ""); err != nil {
		t.Fatal(err)
	}
	tasks, err := desktopTasks(t.Context())
	if err != nil || len(tasks) != 1 || tasks[0].Id != "web" {
		t.Fatal(tasks, err)
	}
}

func TestDesktopCopyCancellation(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	target, err := saveDesktopCopy(ctx, dir, "sample.mp3", func(w io.Writer) error {
		if _, err := w.Write([]byte("第一段")); err != nil {
			return err
		}
		cancel()
		n, err := w.Write([]byte("第二段"))
		if n != 0 || err != context.Canceled {
			t.Errorf("取消后仍写入 %d 字节，错误 %v", n, err)
		}
		return err
	})
	if target != "" || err != context.Canceled {
		t.Fatal(target, err)
	}
	_, err = saveDesktopCopy(ctx, dir, "again.mp3", func(io.Writer) error {
		t.Error("已取消的导出仍启动复制")
		return nil
	})
	if err != context.Canceled {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("取消后目录应为空", entries, err)
	}
}

func TestStandaloneNoOverwrite(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "sample.mp3")
	if err := os.WriteFile(old, []byte("原文件"), 0600); err != nil {
		t.Fatal(err)
	}
	target, err := saveDesktopCopy(t.Context(), dir, "sample.mp3", func(w io.Writer) error { _, err := io.WriteString(w, "新增"); return err })
	if err != nil || target == old {
		t.Fatal(target, err)
	}
	if b, err := os.ReadFile(old); err != nil || string(b) != "原文件" {
		t.Fatal(string(b), err)
	}
}

func TestStandaloneBundles(t *testing.T) {
	standaloneLibrary(t)
	dir, err := filepath.Abs("../core/lxsdk/src/jvmShared/resources/lxscripts")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MUSES_LX_BUNDLE_DIR", dir)
	programs, err := readPackagedPrograms()
	if err != nil || len(programs) == 0 {
		t.Fatal(len(programs), err)
	}
	for _, p := range programs {
		if p.ID == "" || len(p.Source) == 0 {
			t.Fatal(p.ID)
		}
	}
}
