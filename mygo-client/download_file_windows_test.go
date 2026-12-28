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
	"time"
)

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
	raw, err := os.ReadFile(downloadQueuePath())
	if err != nil {
		t.Fatal(err)
	}
	return raw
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
}

func TestDownloadQueueTransitions(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	apply := func(request string) contract.QueueResult {
		t.Helper()
		raw := downloadQueueReply(ctx, []byte(`{"cmd":"transition","request":`+request+`}`))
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
		return string(downloadQueueReply(ctx, []byte(body)))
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
