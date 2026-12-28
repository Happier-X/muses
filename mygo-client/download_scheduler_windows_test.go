package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"muses/mygo-client/internal/contract"
)

func TestDownloadScheduleLifecycle(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	var s downloadScheduler
	const raw = `[{"id":"a","track":{"id":"one","lyrics":"原歌词"},"status":"FAILED"},{"id":"b","track":{"id":"two"},"status":"PAUSED"},{"id":"c","track":{"id":"three"},"status":"COMPLETED"},{"id":"d","track":{"id":"four"},"status":"DOWNLOADING"}]`
	if _, err := updateDownloadFile(ctx, stageQueue(t, raw, nil)); err != nil {
		t.Fatal(err)
	}
	run := func(event, id string, ids ...string) contract.QueueScheduleStep {
		t.Helper()
		data, _ := json.Marshal(downloadFileRequest{Cmd: "schedule", Session: "engine", Event: event, ID: id, Requested: ids})
		reply := s.reply(ctx, data)
		var v struct{ Value *contract.QueueScheduleStep }
		if json.Unmarshal(reply, &v) != nil || v.Value == nil {
			t.Fatal(event, string(reply))
		}
		return *v.Value
	}
	run("open", "")
	if !run("add", "", "missing", "d", "c", "b", "b", "a").Launch || run("add", "", "a").Launch {
		t.Fatal("批次重复启动")
	}
	if next := run("next", ""); next.Task == nil || next.Task.Id != "b" {
		t.Fatal(next)
	}
	run("add", "", "b")
	if !slices.Equal(run("snapshot", "").Scheduled, []string{"a", "b"}) {
		t.Fatal("启动期间重复入队")
	}
	if run("pause", "a").Cancel {
		t.Fatal("暂停等待任务影响当前任务")
	}
	if next := run("next", ""); !next.Stop || next.Task != nil {
		t.Fatal("启动期间重复点击产生了额外任务", next)
	}
	if !run("add", "", "a").Launch {
		t.Fatal("空闲后未重新启动")
	}
	if next := run("next", ""); next.Task == nil || next.Task.Track.Lyrics == nil || *next.Task.Track.Lyrics != "原歌词" {
		t.Fatal(next)
	}
	run("begun", "a")
	if run("add", "", "a").Launch {
		t.Fatal("即时重试不应启动第二个批次")
	}
	if next := run("next", ""); next.Task == nil || next.Task.Id != "a" {
		t.Fatal("即时重试丢失")
	}
	run("add", "", "b")
	if !run("pause", "").Cancel {
		t.Fatal("全部暂停未取消活动任务")
	}
	end, err := s.step(ctx, downloadFileRequest{Session: "engine", Event: "next", Uploading: true})
	if err != nil || end.Stop || end.Raw != nil || len(run("snapshot", "").Scheduled) != 0 {
		t.Fatal(end, err)
	}
}

func TestDownloadScheduleSession(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	var s downloadScheduler
	call := func(session, event string) (downloadStep, error) {
		return s.step(ctx, downloadFileRequest{Session: session, Event: event, Requested: []string{"x"}})
	}
	if _, err := call("old", "open"); err != nil {
		t.Fatal(err)
	}
	var launched atomic.Int32
	var group sync.WaitGroup
	for range 12 {
		group.Go(func() {
			step, err := call("old", "add")
			if err != nil {
				t.Error(err)
			}
			if step.Launch {
				launched.Add(1)
			}
		})
	}
	group.Wait()
	if launched.Load() != 1 {
		t.Fatal(launched.Load())
	}
	if _, err := call("new", "open"); err != nil {
		t.Fatal(err)
	}
	if step, err := call("new", "snapshot"); err != nil || len(step.Scheduled) != 0 {
		t.Fatal(step, err)
	}
	if step, err := call("new", "add"); err != nil || !step.Launch {
		t.Fatal(step, err)
	}
	if _, err := call("old", "reset"); !errors.Is(err, staleDownloadQueue) {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.step(cancelled, downloadFileRequest{Session: "new", Event: "pause"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if step, err := call("new", "snapshot"); err != nil || !slices.Equal(step.Scheduled, []string{"x"}) {
		t.Fatal(step, err)
	}
	writePersonal(t, map[string]any{"download_queue_v1": `[{"id":"x","track":{"id":"legacy"}}]`})
	if step, err := call("new", "next"); err != nil || step.Raw == nil {
		t.Fatal(step, err)
	}
	if _, err := call("new", "reset"); err != nil {
		t.Fatal(err)
	}
	if step, err := call("new", "add"); err != nil || !step.Launch {
		t.Fatal(step, err)
	}
}
