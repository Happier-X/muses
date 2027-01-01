package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"muses/mygo-client/internal/contract"
)

func BenchmarkScheduledDownloadRows(b *testing.B) {
	testRoomLibrary(b)
	items := make([]string, 4096)
	for i := range items {
		items[i] = fmt.Sprintf(`{"id":"%d","track":{"id":"%d","title":"歌曲","artist":"歌手"},"status":"WAITING"}`, i, i)
	}
	if err := os.WriteFile(downloadQueuePath(), []byte("["+strings.Join(items, ",")+"]"), 0600); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		rows, pos, err := scheduledDownloadRows(b.Context())
		if err != nil || len(rows) != len(items) || pos["4095"] != 4095 {
			b.Fatal(len(rows), pos["4095"], err)
		}
	}
}

func TestDownloadScheduleLargeTask(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	const prefix = `{"id":"big","track":{"id":"song","lyrics":"`
	const suffix = `"}}`
	for _, size := range []int{contract.SnapshotLimit, contract.SnapshotLimit + 1} {
		row := prefix + strings.Repeat("x", size-len(prefix)-len(suffix)) + suffix
		if err := os.WriteFile(downloadQueuePath(), []byte("["+row+"]"), 0600); err != nil {
			t.Fatal(err)
		}
		newScheduler := func() *downloadScheduler {
			return &downloadScheduler{session: "test", pending: []string{"big"}}
		}
		step, err := newScheduler().step(ctx, downloadFileRequest{Session: "test", Event: "next"})
		if err != nil || string(step.Raw) != row {
			t.Fatalf("本地任务应保留原始行，大小 %d，错误 %v", len(step.Raw), err)
		}
		reply := newScheduler().reply(ctx, []byte(`{"cmd":"schedule","session":"test","event":"next"}`))
		var out struct{ Value contract.QueueScheduleStep }
		if err := json.Unmarshal(reply, &out); err != nil {
			t.Fatal(err)
		}
		if size == contract.SnapshotLimit {
			if out.Value.FileId != nil || out.Value.Task == nil || out.Value.Task.Id != "big" {
				t.Fatal("达到上限仍应直接返回任务")
			}
		} else if out.Value.Task != nil || out.Value.FileId == nil || *out.Value.FileId != "big" {
			t.Fatal("跨桥任务超限时只应返回任务编号")
		}
	}
}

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

func TestDispatchQueueBatch(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	var s downloadScheduler
	step := func(event, id string) downloadStep {
		t.Helper()
		result, err := s.step(ctx, downloadFileRequest{Session: "engine", Event: event, ID: id})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	dispatch := func(request string) contract.QueueResult {
		t.Helper()
		raw := s.reply(ctx, []byte(`{"cmd":"dispatch","session":"engine","request":`+request+`}`))
		var reply struct{ Value *contract.QueueResult }
		if json.Unmarshal(raw, &reply) != nil || reply.Value == nil || reply.Value.Accepted == nil {
			t.Fatal(string(raw))
		}
		return *reply.Value
	}
	step("open", "")
	const start = `{"cmd":"start","ids":["b","missing","a","done","b","busy","stale"],"expected":{"a":"FAILED","b":"PAUSED","stale":"FAILED","done":"COMPLETED","busy":"DOWNLOADING"},"target":{"kind":"DEVICE","directory":"out"}}`
	if r := dispatch(start); !r.Legacy || r.Launch || s.running {
		t.Fatal("未迁移队列提前启动", r)
	}
	const raw = `[{"id":"a","track":{"id":"one","lyrics":"保留"},"status":"FAILED","error":"失败"},{"id":"b","track":{"id":"two"},"status":"PAUSED"},{"id":"done","track":{"id":"three"},"status":"COMPLETED"},{"id":"busy","track":{"id":"four"},"status":"DOWNLOADING"},{"id":"stale","track":{"id":"five"},"status":"PAUSED"}]`
	if _, err := updateDownloadFile(ctx, stageQueue(t, raw, nil)); err != nil {
		t.Fatal(err)
	}
	if r := dispatch(start); !r.Launch || !r.Changed || len(r.Accepted) != 0 {
		t.Fatal(r)
	}
	if r := dispatch(start); r.Launch || r.Changed {
		t.Fatal("重复启动", r)
	}
	if ids := step("snapshot", "").Scheduled; !slices.Equal(ids, []string{"a", "b"}) {
		t.Fatal(ids)
	}
	const change = `{"cmd":"configure","id":"b","ids":[],"quality":"128k"}`
	if r := dispatch(change); r.Changed || len(r.Accepted) > 0 {
		t.Fatal("排队时被修改", r)
	}
	var task contract.DownloadTask
	if err := json.Unmarshal(step("next", "").Raw, &task); err != nil || task.Id != "a" || task.Error != nil || task.Target == nil || task.Target.Directory != "out" || task.Track.Lyrics == nil || *task.Track.Lyrics != "保留" {
		t.Fatal(task, err)
	}
	if r := dispatch(`{"cmd":"configure","id":"a","quality":"128k"}`); r.Changed || len(r.Accepted) > 0 {
		t.Fatal("已取出任务被修改", r)
	}
	if step("pause", "b").Cancel {
		t.Fatal("暂停等待任务中断了当前任务")
	}
	if r := dispatch(change); !r.Changed || !slices.Equal(r.Accepted, []string{"b"}) {
		t.Fatal("已暂停任务无法修改", r)
	}
	if next := step("next", ""); !next.Stop || len(next.Raw) > 0 {
		t.Fatal("已暂停任务再次启动", next)
	}
}

func TestDispatchQueueIsolation(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	var s downloadScheduler
	if _, err := s.step(ctx, downloadFileRequest{Session: "new", Event: "open"}); err != nil {
		t.Fatal(err)
	}
	const raw = `[{"id":"a","track":{"id":"one"},"status":"FAILED","error":"失败"}]`
	if _, err := updateDownloadFile(ctx, stageQueue(t, raw, nil)); err != nil {
		t.Fatal(err)
	}
	req := downloadFileRequest{Session: "old", Request: contract.QueueTransition{Cmd: "start", Ids: []string{"a"}}}
	if _, err := s.dispatch(ctx, req); !errors.Is(err, staleDownloadQueue) {
		t.Fatal(err)
	}
	req.Session = "new"
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.dispatch(canceled, req); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(downloadQueuePath()); err != nil || string(data) != raw || s.running || len(s.pending) != 0 {
		t.Fatal("失效请求修改了任务", string(data), err)
	}
	if err := os.WriteFile(downloadQueuePath(), []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.dispatch(ctx, req); err == nil || s.running || len(s.pending) != 0 {
		t.Fatal("读取失败仍入队")
	}
	if err := os.WriteFile(downloadQueuePath(), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	var launched, changed atomic.Int32
	var group sync.WaitGroup
	for range 10 {
		group.Go(func() {
			result, err := s.dispatch(ctx, req)
			if err != nil {
				t.Error(err)
			}
			if result.Launch {
				launched.Add(1)
			}
			if result.Changed {
				changed.Add(1)
			}
		})
	}
	group.Wait()
	if launched.Load() != 1 || changed.Load() != 1 || !slices.Equal(s.pending, []string{"a"}) {
		t.Fatal(launched.Load(), changed.Load(), s.pending)
	}
}

func TestDownloadStopCoordination(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	var s downloadScheduler
	step := func(event, id string) downloadStep {
		t.Helper()
		result, err := s.step(ctx, downloadFileRequest{Session: "engine", Event: event, ID: id})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	dispatch := func(req contract.QueueTransition) contract.QueueResult {
		t.Helper()
		data, _ := json.Marshal(downloadFileRequest{Cmd: "dispatch", Session: "engine", Request: req})
		raw := s.reply(ctx, data)
		var out struct{ Value *contract.QueueResult }
		if json.Unmarshal(raw, &out) != nil || out.Value == nil || out.Value.Accepted == nil {
			t.Fatal(string(raw))
		}
		return *out.Value
	}
	execute := func(binding string) {
		t.Helper()
		req := downloadFileRequest{Cmd: "execute", ID: "a", Arguments: json.RawMessage("{}")}
		for _, m := range contract.Methods {
			if m.Name == binding {
				req.Binding = m.ID()
				break
			}
		}
		changed, err := editDownloadQueue(ctx, req)
		if err != nil || changed != true {
			t.Fatal(binding, changed, err)
		}
	}
	step("open", "")
	remove := contract.QueueTransition{Cmd: "remove", Id: new("a")}
	if result := dispatch(remove); !result.Legacy || result.Changed {
		t.Fatal(result)
	}
	raw := `[{"id":"a","track":{"id":"one"},"status":"WAITING"},{"id":"b","track":{"id":"two"},"status":"WAITING"},{"id":"c","track":{"id":"three"},"status":"WAITING"},{"id":"d","track":{"id":"four"},"status":"WAITING"}]`
	if _, err := updateDownloadFile(ctx, stageQueue(t, raw, nil)); err != nil {
		t.Fatal(err)
	}
	dispatch(contract.QueueTransition{Cmd: "start", Ids: []string{"a", "b", "c", "d"}})
	step("next", "")
	execute("taskBegin")
	step("begun", "a")
	for _, req := range []contract.QueueTransition{{Cmd: "pause", Id: new("b")}, {Cmd: "remove", Id: new("c")}} {
		if r := dispatch(req); !r.Changed || r.StopToken != nil {
			t.Fatal("等待任务不应取消当前协程", r)
		}
	}
	if ids := step("snapshot", "").Scheduled; !slices.Equal(ids, []string{"d", "a"}) {
		t.Fatal(ids)
	}
	result := dispatch(remove)
	if result.StopToken == nil || result.Changed {
		t.Fatal("必须先取消协程", result)
	}
	remove.StopToken = result.StopToken
	expectStale := func(req contract.QueueTransition) {
		t.Helper()
		if _, err := s.dispatch(ctx, downloadFileRequest{Session: "engine", Request: req}); !errors.Is(err, staleDownloadQueue) {
			t.Fatal(req, err)
		}
	}
	expectStale(remove)
	expectStale(contract.QueueTransition{Cmd: "pause", Id: remove.Id, StopToken: result.StopToken})
	execute("taskCancel")
	step("next", "")
	if r := dispatch(remove); !r.Changed || r.StopToken != nil {
		t.Fatal(r)
	}
	expectStale(remove)
	if s.active != "d" {
		t.Fatal("误清理了下一条任务", s.active)
	}
	data, err := os.ReadFile(downloadQueuePath())
	var rows []contract.DownloadTask
	if err != nil || json.Unmarshal(data, &rows) != nil || len(rows) != 2 || rows[0].Id != "b" || rows[0].Status != "PAUSED" || rows[1].Id != "d" {
		t.Fatal(string(data), err)
	}
}

func TestDownloadStopRetry(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	var s downloadScheduler
	raw := `[{"id":"a","track":{"id":"one"},"status":"WAITING"},{"id":"b","track":{"id":"two"},"status":"WAITING"},{"id":"c","track":{"id":"three"},"status":"PENDING_UPLOAD","localAudioPath":"cache"}]`
	if _, err := updateDownloadFile(ctx, stageQueue(t, raw, nil)); err != nil {
		t.Fatal(err)
	}
	run := func(event string) {
		t.Helper()
		if _, err := s.step(ctx, downloadFileRequest{Session: "engine", Event: event, ID: "a"}); err != nil {
			t.Fatal(err)
		}
	}
	call := func(r contract.QueueTransition) contract.QueueResult {
		t.Helper()
		out, err := s.dispatch(ctx, downloadFileRequest{Session: "engine", Request: r})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	run("open")
	start := contract.QueueTransition{Cmd: "start", Ids: []string{"a", "b"}}
	call(start)
	run("next")
	pause := contract.QueueTransition{Cmd: "pause"}
	pause.StopToken = call(pause).StopToken
	if pause.StopToken == nil || len(s.pending) != 0 {
		t.Fatal("未暂停整个批次")
	}
	run("next")
	if r := call(pause); !r.Changed || r.StopToken != nil {
		t.Fatal(r)
	}
	data, err := os.ReadFile(downloadQueuePath())
	var rows []contract.DownloadTask
	if err != nil || json.Unmarshal(data, &rows) != nil || len(rows) != 3 || rows[0].Status != "PAUSED" || rows[1].Status != "PAUSED" || rows[2].Status != "PENDING_UPLOAD" {
		t.Fatal(string(data), err)
	}
	call(start)
	run("next")
	run("begun")
	del := contract.QueueTransition{Cmd: "remove", Id: new("a")}
	del.StopToken = call(del).StopToken
	if del.StopToken == nil {
		t.Fatal("缺少取消确认")
	}
	call(start)
	if _, err := s.dispatch(ctx, downloadFileRequest{Session: "engine", Request: del}); !errors.Is(err, staleDownloadQueue) {
		t.Fatal("重试后的旧删除指令生效", err)
	}
	if !slices.Equal(s.pending, []string{"b", "a"}) {
		t.Fatal(s.pending)
	}
}
