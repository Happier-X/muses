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

func TestScrapeSelectionValidation(t *testing.T) {
	s := scrapeService{
		batch: scrapeSnapshot{Stage: "preview", Candidates: []scrapeCandidate{
			{ID: "a", CheckedFields: []string{"title"}},
			{ID: "b", CheckedFields: []string{"artist", "album"}},
		}},
		matches: map[string]*desktopMatch{"a": {}, "b": {}},
	}
	fields := map[string][]string{"b": {"artist", "album"}, "a": {"title"}}
	if err := s.validateScrapeSelection(t.Context(), fields); err != nil || len(fields) != 2 {
		t.Fatal("有效选择应原样保留", err, fields)
	}
	for _, invalid := range []map[string][]string{nil, {"c": {"title"}}, {"b": {"album", "artist"}}} {
		if s.validateScrapeSelection(t.Context(), invalid) != changedScrape {
			t.Fatal("应拒绝失效选择", invalid)
		}
	}
	delete(s.matches, "b")
	if s.validateScrapeSelection(t.Context(), fields) != changedScrape {
		t.Fatal("应拒绝缺少匹配结果的选择")
	}
}

func TestStandaloneScrape(t *testing.T) {
	standaloneLibrary(t)
	ctx := t.Context()
	// 与实际导入一致，曲库只记录解析后的路径。Windows 的临时目录可能使用 8.3 短名。
	root, err := resolveLocalFolder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "sample.mp3")
	raw := append([]byte{0xff, 0xfb, 0x90, 0x00}, make([]byte, 8192)...)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	err = withLibrary(ctx, true, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE sources SET path=? WHERE id='l'", root); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE songs SET path=? WHERE id='z'", path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	prev := nativeScrape.lookup
	defer func() { nativeScrape.lookup = prev }()
	nativeScrape.lookup = func(_ context.Context, r providerRequest) (providerPage, error) {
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
	tasks, e := readPendingUploads(t.Context())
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
	tasks, e = readPendingUploads(t.Context())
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

func TestReviewSearchDoesNotBlockBatchStop(t *testing.T) {
	ctx := t.Context()
	batch, cancel := context.WithCancel(ctx)
	defer cancel()
	svc := &scrapeService{root: appDataDirectory(), stop: cancel, review: newDesktopMatch(songRow{ID: "a", Title: "旧标题"})}
	entered := make(chan struct{}, 1)
	lookupCtx, stopLookup := context.WithCancel(ctx)
	defer stopLookup()
	svc.lookup = func(ctx context.Context, r providerRequest) (providerPage, error) {
		if r.Keyword == "旧搜索" {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-ctx.Done()
			return providerPage{}, ctx.Err()
		}
		return providerPage{Songs: []catalogSong{{Name: "新结果"}}}, nil
	}
	first := make(chan error, 1)
	go func() {
		first <- svc.handle(lookupCtx, singleReviewPath, scrapeRequest{ID: "a", Action: "search", Title: "旧搜索"}, &singleReviewState{})
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("未开始搜索")
	}
	stopped := make(chan error, 1)
	go func() { stopped <- svc.handle(ctx, scrapePath, scrapeRequest{Action: "stop"}, &scrapeSnapshot{}) }()
	select {
	case err := <-stopped:
		if err != nil || batch.Err() == nil {
			t.Fatal("没有停止批量任务", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("批量停止被单曲搜索阻塞")
	}
	var result singleReviewState
	if err := svc.handle(ctx, singleReviewPath, scrapeRequest{ID: "a", Action: "search", Title: "新搜索"}, &result); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-first:
		if err != changedScrape {
			t.Fatal("旧搜索应失效", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("旧搜索没有取消")
	}
	if result.ResolvedTitle != "新结果" || svc.review.view.ResolvedTitle != "新结果" {
		t.Fatal("旧搜索覆盖了新结果")
	}
}

func TestReviewDiagnosticsPreserveEdits(t *testing.T) {
	match := newDesktopMatch(songRow{ID: "a", Title: "原歌曲"})
	match.view.ResolvedTitle = "手动编辑的歌名"
	match.view.Checked = []string{"title"}
	match.view.Text = []singleReviewText{{Title: "已有候选"}}
	match.lyrics = []string{"原歌词"}
	svc := &scrapeService{root: appDataDirectory(), review: match}
	svc.lookup = func(_ context.Context, request providerRequest) (providerPage, error) {
		if request.Keyword != "新搜索词" {
			t.Errorf("诊断未使用当前搜索词：%q", request.Keyword)
		}
		return providerPage{Songs: []catalogSong{{Name: "诊断候选", Artist: "其他歌手"}}}, nil
	}
	var reply singleReviewState
	if err := svc.handle(t.Context(), singleReviewPath, scrapeRequest{ID: "a", Action: "diagnose", Title: "新搜索词"}, &reply); err != nil {
		t.Fatal(err)
	}
	report := reply.Diagnostics
	if report.Query != "新搜索词" || report.Completed == 0 || report.Completed != len(report.Rows) || report.Rows[0].CandidateCount != 1 {
		t.Fatal("诊断进度或结果不正确", report)
	}
	if reply.ResolvedTitle != "手动编辑的歌名" || len(reply.Checked) != 1 || reply.Checked[0] != "title" ||
		len(reply.Text) != 1 || reply.Text[0].Title != "已有候选" || len(svc.review.lyrics) != 1 || svc.review.lyrics[0] != "原歌词" {
		t.Fatal("诊断不应重置审核状态", reply)
	}
}

func TestReviewProgressDoesNotRestartMatch(t *testing.T) {
	match := newDesktopMatch(songRow{ID: "a", Title: "测试"})
	match.view.Text = []singleReviewText{{Title: "已有候选"}}
	svc := &scrapeService{root: appDataDirectory(), review: match}
	request := func(action string, seq int) singleReviewState {
		t.Helper()
		var reply singleReviewState
		if err := svc.handle(t.Context(), singleReviewPath, scrapeRequest{ID: "a", Action: action, Seq: seq}, &reply); err != nil {
			t.Fatal(err)
		}
		return reply
	}
	start := request("matchAi", 0)
	if start.MatchInput == nil || !start.AI.Running {
		t.Fatal("未生成匹配任务")
	}
	if progress := request("", 0); progress.MatchInput != nil || !progress.AI.Running {
		t.Fatal("进度查询不应重新下发匹配任务")
	}
	if done := request("finishAi", start.MatchInput.Seq); !done.AI.Ready || done.AI.Running {
		t.Fatal("匹配未正确完成")
	}
}

func TestStopBatchKeepsInFlightSongPending(t *testing.T) {
	standaloneLibrary(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	svc := &scrapeService{stop: cancel, batch: scrapeSnapshot{Stage: "matching", Current: 1, Total: 2, Candidates: []scrapeCandidate{{ID: "done"}}}}
	entered := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.matchBatch(ctx, []string{"z"}, func(request context.Context, _ providerRequest) (providerPage, error) {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-request.Done()
			return providerPage{}, request.Err()
		})
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("没有启动匹配")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("停止后没有返回预览")
	}
	b := svc.batch
	if b.Stage != "preview" || b.Current != 1 || len(b.Candidates) != 1 || len(b.NetworkFailed)+len(b.Unmatched) != 0 {
		t.Fatal(b)
	}
}
