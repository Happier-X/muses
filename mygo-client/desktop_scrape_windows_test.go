package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestStandaloneScrape(t *testing.T) {
	standaloneLibrary(t)
	ctx := t.Context()
	root := t.TempDir()
	path := filepath.Join(root, "sample.mp3")
	raw := append([]byte{0xff, 0xfb, 0x90, 0x00}, make([]byte, 8192)...)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	err := withLibrary(ctx, true, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE sources SET path=? WHERE id='l'", root); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE songs SET path=? WHERE id='z'", path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	prev := reviewLookup
	defer func() { reviewLookup = prev }()
	reviewLookup = func(_ context.Context, r providerRequest) (providerPage, error) {
		return providerPage{Songs: []catalogSong{{Name: "Alpha", Artist: "模拟歌手", Album: "测试专辑"}}}, nil
	}
	var b scrapeSnapshot
	send := func(body any) {
		t.Helper()
		b = scrapeSnapshot{}
		if err := call(ctx, scrapePath, body, &b); err != nil {
			t.Fatal(err)
		}
	}
	send(map[string]string{"action": "enqueue", "id": "z"})
	if len(b.QueueIDs) != 1 || b.QueueIDs[0] != "z" {
		t.Fatal(b)
	}
	send(map[string]string{"action": "start"})
	wait := func(stage string) {
		t.Helper()
		end := time.Now().Add(5 * time.Second)
		for b.Stage == stage && time.Now().Before(end) {
			time.Sleep(10 * time.Millisecond)
			send(nil)
		}
	}
	wait("matching")
	if len(b.Candidates) != 1 || len(b.Candidates[0].CheckedFields) != 2 {
		t.Fatal(b)
	}
	send(map[string]any{"action": "apply", "revision": b.Revision, "fields": map[string][]string{"z": b.Candidates[0].CheckedFields}})
	wait("writing")
	if len(b.Results) != 1 || b.Results[0].Status != "success" {
		t.Fatal(b)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.HasSuffix(data, raw) || len(data) == len(raw) {
		t.Fatal(len(data), err)
	}
	song, err := scrapeSong(ctx, "z")
	if err != nil || song.Artist.String != "模拟歌手" {
		t.Fatal(song, err)
	}
	undo := map[string]string{"action": "undo", "id": b.JournalID}
	if err = os.WriteFile(path, append(data, 1), 0600); err != nil {
		t.Fatal(err)
	}
	if err = call(ctx, scrapePath, undo, &b); err == nil {
		t.Fatal("未拒绝覆盖已改动的音频")
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	send(undo)
	data, err = os.ReadFile(path)
	if err != nil || !bytes.Equal(data, raw) {
		t.Fatal(len(data), err)
	}
	var review singleReviewState
	if err = call(ctx, singleReviewPath, map[string]any{"action": "open", "id": "z"}, &review); err != nil || len(review.Text) == 0 {
		t.Fatal(review, err)
	}
}

func TestStandalonePendingDAV(t *testing.T) {
	standaloneLibrary(t)
	saveTestDAVPassword(t)
	ctx := t.Context()
	original := append([]byte{0xff, 0xfb, 0x90, 0}, make([]byte, 512)...)
	content := original
	var mu sync.Mutex
	failed := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "GET" {
			w.Header().Set("ETag", `"abc"`)
			w.Header().Set("Content-Length", fmt.Sprint(len(content)))
			w.Write(content)
			return
		}
		if r.Method != "PUT" || r.Header.Get("If-Match") != `"abc"` {
			t.Error("写回没有版本保护")
			w.WriteHeader(412)
			return
		}
		if !failed {
			failed = true
			w.WriteHeader(503)
			return
		}
		content, _ = io.ReadAll(r.Body)
		w.WriteHeader(204)
	}))
	defer server.Close()
	err := withLibrary(ctx, true, func(tx *sql.Tx) error {
		if _, e := tx.ExecContext(ctx, "UPDATE sources SET url=?,username='test',path='/' WHERE id='w'", server.URL); e != nil {
			return e
		}
		_, e := tx.ExecContext(ctx, "UPDATE songs SET sourceType='WEBDAV',sourceId='w',path=? WHERE id='a'", server.URL+"/sample.mp3")
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	row, err := scrapeSong(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	m := newDesktopMatch(row)
	m.view.ResolvedArtist = "测试"
	m.available()
	err = writeDesktopSong(ctx, "test", m, []string{"artist"})
	if err == nil {
		t.Fatal("错误上传被当作成功")
	}
	tasks, e := readPendingUploads()
	if e != nil || len(tasks) != 1 {
		t.Fatal(tasks, e, err)
	}
	dir := t.TempDir()
	if err = updateDownloadPreferences(ctx, "directory", dir, &downloadPreferences{}); err != nil {
		t.Fatal(err)
	}
	if _, err = changeDownload(ctx, "exportScrapeUpload", tasks[0].ID, ""); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if err = uploadPending(ctx, tasks[0].ID); err != nil {
		t.Fatal(err)
	}
	tasks, e = readPendingUploads()
	if e != nil || len(tasks) != 0 {
		t.Fatal(tasks, e)
	}
	row, err = scrapeSong(ctx, "a")
	if err != nil || row.Artist.String != "测试" {
		t.Fatal(row, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(content) == len(original) || !bytes.HasSuffix(content, original) {
		t.Fatal("补传文件不完整")
	}
}
