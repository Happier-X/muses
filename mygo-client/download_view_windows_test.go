package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

func TestDownloadViewWithoutEngine(t *testing.T) {
	testRoomLibrary(t)
	withoutEngine(t)
	if err := os.Remove(filepath.Join(os.Getenv("LOCALAPPDATA"), "Muses", "engine.json")); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	writePersonal(t, map[string]any{
		"download_target_v1": `{"kind":"WEBDAV","sourceId":"w"}`,
		"download_queue_v1": `[
 {"id":"first","status":"DOWNLOADING","downloadedBytes":15,"totalBytes":70},
 {"id":"upload","status":"UPLOADING","localAudioPath":"test","target":{"kind":"WEBDAV","sourceId":"w"},"transferredBytes":40,"transferTotalBytes":90},
 {"id":"device","status":"SAVING","localAudioPath":"test"},
 {"id":"saved","status":"COMPLETED"},
 {"id":"fail","status":"FAILED","error":"失败原因"}]`,
		"favorite_songs_v1": `[{"liked":true,"track":{"id":"online:one","title":"收藏","reference":"muslx://wy/YQ"}}]`,
	})
	prefs := filepath.Join(appDataDirectory(), "muses_settings.preferences_pb")
	before, err := os.ReadFile(prefs)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(appDataDirectory(), "pending-scrape-uploads")
	q, err := loadDownloadQueue(ctx)
	if err != nil || len(q.Tasks) != 5 || q.MissingFavorites != 1 || q.running() {
		t.Fatal(q, err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("浏览时不应创建补传目录", err)
	}
	for i, status := range []string{"PAUSED", "PENDING_UPLOAD", "PAUSED", "COMPLETED", "FAILED"} {
		if q.Tasks[i].Status != status {
			t.Fatal(q.Tasks[i])
		}
	}
	if q.Tasks[0].Bytes != 15 || q.Tasks[1].Bytes != 40 || q.Tasks[1].TotalBytes != 90 || q.Tasks[4].Error != "失败原因" {
		t.Fatal(q.Tasks)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "tasks.json")
	raw := []byte(`[{"id":"s1","sourceId":"w","title":"待补传","queued":true,"uploading":true},{"id":"s2","sourceId":"removed","error":"中断"}]`)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	q, err = loadDownloadQueue(ctx)
	if err != nil || len(q.ScrapeUploads) != 2 || q.ScrapeUploads[0].Source != "远程" || q.ScrapeUploads[1].Source != "原 WebDAV 音源不可用" || q.ScrapeUploads[0].Queued || q.ScrapeUploads[0].Uploading {
		t.Fatal(q, err)
	}
	if after, err := os.ReadFile(prefs); err != nil || !bytes.Equal(after, before) {
		t.Fatal("浏览改写了下载队列", err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, raw) {
		t.Fatal("浏览改写了补传记录", err)
	}
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadDownloadQueue(ctx); err == nil {
		t.Fatal("损坏的补传记录被当成空列表")
	}
}

func TestDownloadViewConnectionState(t *testing.T) {
	testRoomLibrary(t)
	withoutEngine(t)
	writePersonal(t, map[string]any{"download_queue_v1": `[{"id":"a","status":"DOWNLOADING"}]`})
	ctx := t.Context()
	cause := error(windows.WSAECONNREFUSED)
	local.Transport = roundTrip(func(*http.Request) (*http.Response, error) { return nil, cause })
	q, err := loadDownloadQueue(ctx)
	if err != nil || len(q.Tasks) != 1 || q.Tasks[0].Status != "PAUSED" {
		t.Fatal(q, err)
	}
	cause = context.DeadlineExceeded
	if _, err := loadDownloadQueue(ctx); !errors.Is(err, cause) {
		t.Fatal("超时不能推断引擎已停止", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := loadDownloadQueue(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	local.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"scheduledTaskIds":[],"scheduledScrapeIds":[]}`))}, nil
	})
	q, err = loadDownloadQueue(ctx)
	if err != nil || !q.running() || q.Tasks[0].Status != "DOWNLOADING" {
		t.Fatal(q, err)
	}
}

func TestDownloadViewPolling(t *testing.T) {
	v := newDetailTestScreen(t)
	var count atomic.Int32
	local.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != downloadsPath {
			return nil, errors.New("未预期的请求")
		}
		n := count.Add(1)
		raw := `{"tasks":[],"missingFavorites":0}`
		if n > 1 {
			raw = `{"tasks":[{"id":"one","title":"下载中歌曲","active":true,"status":"DOWNLOADING"}],"missingFavorites":0}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})
	var router *ui.Router
	tt := ui.NewTester(func() { router = ui.NewRouter("/downloads"); v.downloadsScreen(router, ui.NewScrollState()) }, 640, 800)
	defer checkAndCloseUI(t, tt)
	wait := func(label string) {
		t.Helper()
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
			tt.Advance(time.Millisecond)
			if _, ok := tt.Find(label); ok {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal(label, tt.Texts(), count.Load())
	}
	wait("还没有下载任务")
	tt.Advance(10 * time.Second)
	if count.Load() != 1 {
		t.Fatal("空闲队列刷新过快")
	}
	tt.Advance(3 * time.Second)
	wait("下载中歌曲")
	tt.Advance(3 * time.Second)
	for deadline := time.Now().Add(3 * time.Second); count.Load() < 3 && time.Now().Before(deadline); {
		tt.Advance(time.Millisecond)
		time.Sleep(time.Millisecond)
	}
	if count.Load() != 3 {
		t.Fatal("下载中没有加快刷新", count.Load())
	}
	router.Push("/other")
	tt.Advance(time.Minute)
	if count.Load() != 3 {
		t.Fatal("离开页面后仍在刷新")
	}
}
