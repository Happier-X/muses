package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"muses/mygo-client/internal/contract"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/sys/windows"
)

func TestDownloadViewPollingSharingViolation(t *testing.T) {
	standaloneLibrary(t)
	path := downloadQueuePath()
	if err := os.WriteFile(path, []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		handle, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if handle != windows.InvalidHandle {
				windows.CloseHandle(handle)
			}
		}()
		start := time.Now()
		if _, err := downloadPreferencesSnapshot(t.Context(), ""); !errors.Is(err, windows.ERROR_SHARING_VIOLATION) || time.Since(start) != 200*time.Millisecond {
			t.Fatalf("持续占用应在有限重试后返回共享冲突，耗时 %v，错误 %v", time.Since(start), err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Millisecond)
		defer cancel()
		if _, err := downloadPreferencesSnapshot(ctx, ""); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("等待队列时应响应取消，得到 %v", err)
		}
		done := make(chan error, 3)
		go func() {
			_, err := downloadPreferencesSnapshot(t.Context(), "")
			done <- err
		}()
		go func() {
			_, err := desktopTasks(t.Context())
			done <- err
		}()
		go func() {
			_, _, err := scheduledDownloadRows(t.Context())
			done <- err
		}()
		time.Sleep(30 * time.Millisecond)
		windows.CloseHandle(handle)
		handle = windows.InvalidHandle
		for range 3 {
			if err := <-done; err != nil {
				t.Errorf("解除占用后应能读取队列，得到 %v", err)
			}
		}
	})
}

func stageQueue(t *testing.T, raw string, revision *string) downloadFileRequest {
	t.Helper()
	f, err := os.CreateTemp(appDataDirectory(), ".muses-queue-*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(raw)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	return downloadFileRequest{Cmd: "commit", Stage: filepath.Base(f.Name()), Revision: revision}
}

func queueBytes(t *testing.T) []byte {
	t.Helper()
	// 真实引擎可能正在替换队列，按写入端的锁协议读取稳定快照。
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	unlock, err := lockPlayerFile(ctx, downloadQueuePath())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	raw, err := os.ReadFile(downloadQueuePath())
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestDownloadRejectedAudioRetry(t *testing.T) {
	const initial = `[{"id":"a","track":{"id":"song","lyrics":"原歌词"},"quality":"flac","target":{"kind":"WEBDAV","directory":"music"},
		"status":"PREPARING","localAudioPath":"试听.flac","localAudioHash":"旧摘要","localLyrics":"缓存歌词","resumeValidator":"old",
		"downloadedBytes":42,"totalBytes":42,"transferredBytes":12,"transferTotalBytes":42,"actualQualityLabel":"无损","extra":7}]`
	for _, tc := range []struct {
		name                string
		host, reject, pause bool
		want                contract.DownloadStatus
	}{
		{"桌面缓存过短", false, true, false, "FAILED"},
		{"宿主缓存过短", true, true, false, "FAILED"},
		{"桌面网络异常", false, false, false, "PENDING_UPLOAD"},
		{"宿主网络异常", true, false, false, "PENDING_UPLOAD"},
		{"拦截时暂停", false, true, true, "PAUSED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testRoomLibrary(t)
			ctx := t.Context()
			if _, err := updateDownloadFile(ctx, stageQueue(t, initial, nil)); err != nil {
				t.Fatal(err)
			}
			var rows []contract.DownloadTask
			if err := json.Unmarshal([]byte(initial), &rows); err != nil {
				t.Fatal(err)
			}
			if tc.host {
				method := "taskError"
				if tc.reject {
					method = "taskRejectAudio"
				}
				req := downloadFileRequest{Cmd: "execute", ID: "a", Arguments: json.RawMessage(`{"message":"失败"}`)}
				for _, m := range contract.Methods {
					if m.Name == method {
						req.Binding = m.ID()
					}
				}
				if changed, err := editDownloadQueue(ctx, req); err != nil || changed != true {
					t.Fatal(changed, err)
				}
			} else {
				failure := errors.New("失败")
				if tc.reject {
					failure = &truncatedDownloadError{"失败"}
				}
				status, patch := desktopDownloadFailure(&rows[0], failure, tc.pause)
				if err := saveDesktopTask(ctx, &rows[0], status, patch); err != nil {
					t.Fatal(err)
				}
			}
			raw := queueBytes(t)
			var saved []contract.DownloadTask
			if err := json.Unmarshal(raw, &saved); err != nil || len(saved) != 1 {
				t.Fatal(string(raw), err)
			}
			task := saved[0]
			if task.Status != tc.want || task.Quality != "flac" || task.Target == nil || task.Target.Directory != "music" ||
				task.Track.Lyrics == nil || *task.Track.Lyrics != "原歌词" || !bytes.Contains(raw, []byte(`"extra":7`)) {
				t.Fatal(string(raw))
			}
			if tc.reject {
				if task.LocalAudioPath != nil || task.LocalAudioHash != nil || task.LocalLyrics != nil || task.ResumeValidator != nil ||
					task.DownloadedBytes != 0 || task.TotalBytes != nil || task.TransferredBytes != 0 || task.TransferTotalBytes != nil || task.ActualQualityLabel != nil {
					t.Fatal("重试仍会复用已拒绝的缓存", string(raw))
				}
			} else if task.LocalAudioPath == nil || task.LocalAudioHash == nil || task.DownloadedBytes != 42 {
				t.Fatal("普通失败丢失有效缓存", string(raw))
			}
		})
	}
}

func TestDownloadQueueMigration(t *testing.T) {
	testRoomLibrary(t)
	withoutEngine(t)
	ctx := t.Context()
	writePersonal(t, map[string]any{"download_queue_v1": `[{"id":"old","track":{"id":"a","title":"旧任务"}}]`})
	legacy := filepath.Join(appDataDirectory(), "muses_settings.preferences_pb")
	before, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		state, err := readDownloadState(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		tasks, err := state.tasks(nil, false)
		if err != nil || want == "" && len(tasks) != 0 || want != "" && (len(tasks) != 1 || tasks[0].ID != want) {
			t.Fatal(tasks, err)
		}
	}
	check("old")
	raw := `[{"id":"new","track":{"id":"online:x","title":"新任务","coverUri":"https://example.invalid/x"},"status":"COMPLETED"}]`
	if ok, err := updateDownloadFile(ctx, stageQueue(t, raw, nil)); !ok || err != nil {
		t.Fatal(err)
	}
	check("new")
	if uri, _ := resolveCover(ctx, "download:new"); uri != "https://example.invalid/x" {
		t.Fatal(uri)
	}
	if _, items, err := readRecProfile(ctx); err != nil || len(items) != 1 || items[0].Track.Title != "新任务" {
		t.Fatal(items, err)
	}
	rev := fmt.Sprintf("%x", sha256.Sum256(queueBytes(t)))
	if _, err := updateDownloadFile(ctx, stageQueue(t, "[]", nil)); !errors.Is(err, staleDownloadQueue) {
		t.Fatal(err)
	}
	reader, err := os.Open(downloadQueuePath())
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	release := time.AfterFunc(40*time.Millisecond, func() { reader.Close() })
	defer release.Stop()
	if ok, err := updateDownloadFile(ctx, stageQueue(t, "[]", &rev)); !ok || err != nil {
		t.Fatal(err)
	}
	check("")
	if after, err := os.ReadFile(legacy); err != nil || !bytes.Equal(before, after) {
		t.Fatal("改写了旧设置", err)
	}
}

func TestDownloadFileProgress(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	initial := `[{"id":"a","track":{"id":"one"},"status":"DOWNLOADING","resumeValidator":"old","totalBytes":57,"localLyrics":"原内容","extra":123},{"id":"b","track":{"id":"two"},"status":"UPLOADING","transferredBytes":9}]`
	if _, err := updateDownloadFile(ctx, stageQueue(t, initial, nil)); err != nil {
		t.Fatal(err)
	}
	rev := fmt.Sprintf("%x", sha256.Sum256(queueBytes(t)))
	count := int64(42)
	msg := "等待服务器保存"
	changes := []downloadFileRequest{
		{Cmd: "progress", ID: "a", Patch: contract.TransferPatch{Phase: "DOWNLOADING", DownloadedBytes: &count, ClearTotalBytes: true, ClearResumeValidator: true}},
		{Cmd: "progress", ID: "b", Patch: contract.TransferPatch{Phase: "UPLOADING", TransferMessage: &msg}},
	}
	var group sync.WaitGroup
	for _, change := range changes {
		group.Go(func() {
			if ok, err := updateDownloadFile(ctx, change); !ok || err != nil {
				t.Error(ok, err)
			}
		})
	}
	group.Wait()
	if _, err := updateDownloadFile(ctx, stageQueue(t, initial, &rev)); !errors.Is(err, staleDownloadQueue) {
		t.Fatal("旧快照覆盖了下载进度", err)
	}
	value := queueBytes(t)
	for _, part := range []string{`"downloadedBytes":42`, `"transferredBytes":9`, msg, "原内容", `"extra":123`} {
		if !bytes.Contains(value, []byte(part)) {
			t.Fatal(part, string(value))
		}
	}
	if bytes.Contains(value, []byte("resumeValidator")) || bytes.Contains(value, []byte("totalBytes")) {
		t.Fatal(string(value))
	}
	if ok, err := updateDownloadFile(ctx, changes[0]); err != nil || ok {
		t.Fatal("重复写入", err)
	}
	changes[1].ID = "a"
	if ok, err := updateDownloadFile(ctx, changes[1]); err != nil || ok {
		t.Fatal("错误阶段", err)
	}
}

func TestDownloadQueuePreservesInvalidData(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	for _, raw := range []string{"null", "{", `[{}]`, `[{"id":"a","track":{"id":"b"}},{"id":"a","track":{"id":"c"}}]`} {
		if _, err := updateDownloadFile(ctx, stageQueue(t, raw, nil)); !errors.Is(err, invalidDownloadQueue) {
			t.Fatal(raw, err)
		}
	}
	if _, err := updateDownloadFile(ctx, downloadFileRequest{Cmd: "commit", Stage: "../.muses-queue-1.tmp"}); !errors.Is(err, invalidDownloadQueue) {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := updateDownloadFile(cancelled, stageQueue(t, "[]", nil)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := os.WriteFile(downloadQueuePath(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	rev := fmt.Sprintf("%x", sha256.Sum256([]byte("{")))
	if _, err := updateDownloadFile(ctx, stageQueue(t, "[]", &rev)); !errors.Is(err, invalidDownloadQueue) {
		t.Fatal(err)
	}
	if string(queueBytes(t)) != "{" {
		t.Fatal("覆盖了损坏的文件")
	}
	for _, tail := range []string{`{"id":"a","track":{"id":"two"}}`, `{"id":"b"}`} {
		raw := `[{"id":"a","track":{"id":"one"}},` + tail + "]"
		if err := os.WriteFile(downloadQueuePath(), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		for _, cmd := range []string{"remove", "execute"} {
			_, err := editDownloadQueue(ctx, downloadFileRequest{Cmd: cmd, ID: "a"})
			if !errors.Is(err, invalidDownloadQueue) || string(queueBytes(t)) != raw {
				t.Fatalf("%s 命中首行后没有保留异常队列，错误 %v", cmd, err)
			}
		}
	}
}

func TestDownloadQueueTransitions(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	apply := func(request string) contract.QueueResult {
		t.Helper()
		raw := new(downloadScheduler).reply(ctx, []byte(`{"cmd":"transition","request":`+request+`}`))
		var response struct{ Value *contract.QueueResult }
		if json.Unmarshal(raw, &response) != nil || response.Value == nil || response.Value.Accepted == nil {
			t.Fatal(string(raw))
		}
		return *response.Value
	}
	if !apply(`{"cmd":"recover"}`).Legacy {
		t.Fatal("旧设置未交给宿主迁移")
	}
	initial := `[{"id":"z","track":{"id":"one"},"target":{},"error":"失败","extra":42},{"id":"a","track":{"id":"two"},"status":"DOWNLOADING","resumeValidator":"tag","downloadedBytes":123},{"id":"b","track":{"id":"three"},"status":"UPLOADING","target":{"kind":"WEBDAV"},"localAudioPath":"saved"},{"id":"c","track":{"id":"four"},"status":"COMPLETED"}]`
	if _, err := updateDownloadFile(ctx, stageQueue(t, initial, nil)); err != nil {
		t.Fatal(err)
	}
	if r := apply(`{"cmd":"recover"}`); !r.Changed || !slices.Equal(r.Accepted, []string{"a", "b"}) {
		t.Fatal(r)
	}
	if r := apply(`{"cmd":"recover"}`); r.Changed || len(r.Accepted) != 0 {
		t.Fatal(r)
	}
	if r := apply(`{"cmd":"start","ids":["a","b","c","z"],"expected":{"a":"PAUSED","b":"UPLOADING","c":"COMPLETED","z":"WAITING"},"target":{"kind":"LOCAL","directory":"out"}}`); !r.Changed || !slices.Equal(r.Accepted, []string{"z", "a"}) {
		t.Fatal(r)
	}
	if r := apply(`{"cmd":"configure","id":"a","ids":["a"],"quality":"128k"}`); r.Changed || len(r.Accepted) != 0 {
		t.Fatal(r)
	}
	if r := apply(`{"cmd":"configure","id":"a","quality":"128k"}`); !r.Changed {
		t.Fatal(r)
	}
	if r := apply(`{"cmd":"pause"}`); !r.Changed || !slices.Equal(r.Accepted, []string{"z", "a"}) {
		t.Fatal(r)
	}
	var rows []contract.DownloadTask
	raw := queueBytes(t)
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(`"extra":42`)) || rows[0].Target.Kind != "" || rows[0].Error != nil || rows[1].Error != nil || rows[1].DownloadedBytes != 123 || *rows[1].ResumeValidator != "tag" || rows[1].Quality != "128k" || rows[1].Target.Directory != "out" || rows[2].Status != "PENDING_UPLOAD" || *rows[2].LocalAudioPath != "saved" || rows[3].Status != "COMPLETED" {
		t.Fatal(string(raw))
	}
}

func TestDownloadQueueInsertAndRemove(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	call := func(body string) string {
		t.Helper()
		return string(new(downloadScheduler).reply(ctx, []byte(body)))
	}
	const insert = `{"cmd":"insert","task":{"id":"new","track":{"id":"song","lyrics":"原歌词"},"quality":"flac"}}`
	if reply := call(insert); reply != `{"value":null}` {
		t.Fatal(reply)
	}
	initial := `[{"id":"active","track":{"id":"other"},"status":"DOWNLOADING","downloadedBytes":123,"extra":9},{"id":"old","track":{"id":"song"},"status":"COMPLETED"}]`
	if _, err := updateDownloadFile(ctx, stageQueue(t, initial, nil)); err != nil {
		t.Fatal(err)
	}
	check := func(body, part string) {
		t.Helper()
		reply := call(body)
		if !bytes.Contains([]byte(reply), []byte(part)) {
			t.Fatal(body, reply)
		}
	}
	check(insert, "歌曲已在下载队列中")
	check(`{"cmd":"remove","id":"active"}`, "队列已变化")
	check(`{"cmd":"insert","previous":"active","task":{"id":"other2","track":{"id":"other"}}}`, "队列已变更")
	check(`{"cmd":"insert","task":{"id":"active","track":{"id":"third"}}}`, "队列已变化")
	if string(queueBytes(t)) != initial {
		t.Fatal("拒绝操作时改写了队列")
	}
	replace := `{"cmd":"insert","previous":"old","task":{"id":"new","track":{"id":"song","lyrics":"原歌词"},"quality":"flac"}}`
	check(replace, `"index":1`)
	check(replace, "队列已变更")
	check(`{"cmd":"remove","id":"old"}`, `"value":false`)
	check(`{"cmd":"insert","task":{"id":"last","track":{"id":"third"}}}`, `"index":-1`)
	raw := queueBytes(t)
	var rows []contract.DownloadTask
	if json.Unmarshal(raw, &rows) != nil || len(rows) != 3 || rows[0].DownloadedBytes != 123 || rows[1].Id != "new" || rows[1].Quality != "flac" || rows[1].Track.Lyrics == nil || *rows[1].Track.Lyrics != "原歌词" || rows[2].Id != "last" || !bytes.Contains(raw, []byte(`"extra":9`)) {
		t.Fatal(string(raw))
	}
	check(`{"cmd":"remove","id":"new"}`, `"value":true`)
	check(`{"cmd":"remove","id":"new"}`, `"value":false`)
	check(insert, `"index":-1`)
}

func TestDownloadQueueConcurrentInsert(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	if _, err := updateDownloadFile(ctx, stageQueue(t, "[]", nil)); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for i := range 5 {
		group.Go(func() {
			task := fmt.Sprintf(`{"id":"task%d","track":{"id":"same"}}`, i)
			if _, err := editDownloadQueue(ctx, downloadFileRequest{Cmd: "insert", Task: json.RawMessage(task)}); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	rows, _, err := downloadRows(queueBytes(t), "", "")
	if err != nil || len(rows) != 1 {
		t.Fatal(len(rows), err)
	}
}

func TestFileFavoriteBatch(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	initial := `[{"id":"r","track":{"id":"old","title":"同一首歌","artist":"甲"},"status":"PAUSED","downloadedBytes":26,"extra":7},{"id":"done","track":{"id":"b"},"status":"COMPLETED"}]`
	if _, err := updateDownloadFile(ctx, stageQueue(t, initial, nil)); err != nil {
		t.Fatal(err)
	}
	req := downloadFileRequest{Cmd: "favorites", Quality: new("flac"), Plan: contract.FavoriteBatch{Queue: []string{"r", "done"}, Selected: []string{"a", "b"}, Remove: []string{"done"}, Add: []string{"b"}, Resume: map[string]string{"r": "PAUSED"}}, Favorites: []contract.FavoriteSelection{
		{Liked: true, Track: contract.DownloadTrack{Id: "a", Title: "同一首歌", Artist: new("甲")}},
		{Liked: true, Track: contract.DownloadTrack{Id: "b", Title: "另一首", Lyrics: new("歌词")}},
	}}
	apply := func() contract.FavoriteQueueResult {
		t.Helper()
		v, err := editDownloadQueue(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return v.(contract.FavoriteQueueResult)
	}
	req.Favorites[1].Liked = false
	if r := apply(); r.Accepted != nil || r.Changed {
		t.Fatal(r)
	}
	req.Favorites[1].Liked = true
	req.Plan.Resume["r"] = "FAILED"
	if r := apply(); r.Accepted != nil || string(queueBytes(t)) != initial {
		t.Fatal(r)
	}
	req.Plan.Resume["r"] = "PAUSED"
	r := apply()
	var rows []contract.DownloadTask
	raw := queueBytes(t)
	if !r.Changed || r.Accepted == nil || json.Unmarshal(raw, &rows) != nil || len(rows) != 2 || !bytes.Contains(raw, []byte(`"extra":7`)) {
		t.Fatal(r, string(raw))
	}
	if rows[0].DownloadedBytes != 26 || (*r.Accepted)["r"] != "PAUSED" || rows[1].Quality != "flac" || rows[1].Track.Lyrics == nil || *rows[1].Track.Lyrics != "歌词" || (*r.Accepted)[rows[1].Id] != "WAITING" {
		t.Fatal(string(raw))
	}
	if r := apply(); r.Accepted != nil || !bytes.Equal(raw, queueBytes(t)) {
		t.Fatal("重复批次修改了队列")
	}
}

func TestFileDownloadExecution(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	initial := `[{"id":"t","track":{"id":"a","lyrics":"原歌词"},"extra":9007199254740993,"error":"失败"}]`
	if _, err := updateDownloadFile(ctx, stageQueue(t, initial, nil)); err != nil {
		t.Fatal(err)
	}
	apply := func(cmd, args string, want bool) {
		t.Helper()
		req := downloadFileRequest{Cmd: "execute", ID: "t", Arguments: json.RawMessage(args)}
		for _, m := range contract.Methods {
			if m.Stage == "taskFlow" && m.Command == cmd {
				req.Binding = m.ID()
			}
		}
		if cmd == "cached" {
			req.Embedded = new("本地歌词")
		}
		data, _ := json.Marshal(req)
		reply := new(downloadScheduler).reply(ctx, data)
		if string(reply) != fmt.Sprintf(`{"value":%t}`, want) {
			t.Fatal(cmd, string(reply))
		}
	}
	apply("begin", "{}", true)
	apply("downloading", `{"quality":"flac"}`, true)
	apply("cancel", "{}", true)
	apply("metadata", "{}", false)
	apply("begin", "{}", true)
	apply("metadata", "{}", true)
	apply("cached", `{"path":"file","hash":"hash","warnings":[]}`, true)
	const transfer = `{"target":{"kind":"WEBDAV"},"total":500,"warnings":[]}`
	apply("transfer", transfer, true)
	apply("savedBytes", `{"bytes":12,"total":500}`, true)
	apply("error", `{"message":"失败"}`, true)
	apply("savedBytes", `{"bytes":99,"total":500}`, false)
	var rows []contract.DownloadTask
	if err := json.Unmarshal(queueBytes(t), &rows); err != nil || rows[0].Status != "PENDING_UPLOAD" || rows[0].TransferredBytes != 12 || rows[0].LocalLyrics == nil || *rows[0].LocalLyrics != "本地歌词" {
		t.Fatal(string(queueBytes(t)))
	}
	apply("begin", "{}", true)
	apply("transfer", transfer, true)
	apply("complete", `{"location":"out","total":500,"warnings":[],"skipped":false}`, true)
	apply("cancel", "{}", false)
	apply("error", `{"message":"迟到"}`, false)
	raw := queueBytes(t)
	var done []contract.DownloadTask
	if json.Unmarshal(raw, &done) != nil || done[0].Status != "COMPLETED" || done[0].LocalLyrics != nil || done[0].LocalAudioPath != nil || !bytes.Contains(raw, []byte("原歌词")) || !bytes.Contains(raw, []byte("9007199254740993")) {
		t.Fatal(string(raw))
	}
}
