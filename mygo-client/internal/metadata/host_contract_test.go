package metadata

import (
	"muses/mygo-client/internal/contract"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWriteBatchAndUndo(t *testing.T) {
	kinds := make([]any, 203)
	for i := range kinds {
		kinds[i] = "LOCAL"
	}
	kinds[0], kinds[198] = "WEBDAV", "WEBDAV"
	p := writePlan(object{"cmd": "batch", "types": kinds}).(contract.WriteBatch)
	if p.Journal == "" || p.Parallel != 2 || len(p.Local) != 201 || !slices.Equal(p.Remote, []int32{0, 198}) || len(p.Snapshots) != 200 || p.Snapshots[0] != 3 || p.Snapshots[199] != 202 {
		t.Fatal(p)
	}
	changes := object{"coverUri": "x", "coverRemoteUrl": "y", "title": "标题"}
	tags := writePlan(object{"cmd": "tags", "requested": true, "bytes": 0, "changes": changes}).(contract.WritableTags)
	if tags.Embed || tags.Written || tags.Changes.CoverUri != nil || tags.Changes.CoverRemoteUrl != nil || tags.Changes.Title == nil {
		t.Fatal(tags)
	}
	summary := writePlan(object{"cmd": "summary", "confirmed": []bool{true, false, true, true}, "reverted": []bool{true, true, false}}).(contract.RestoreSummary)
	if summary.Result.Reverted != 1 || summary.Result.Failed != 3 || summary.Result.Unconfirmed != 1 || !slices.Equal(summary.Remaining, []int32{1, 2, 3}) {
		t.Fatal(summary)
	}
}
func TestScheduleTransitions(t *testing.T) {
	add := obj(step(t, "downloadControl", object{"cmd": "scheduleAdd", "pending": []string{"a"}, "requested": []string{"b", "a", "c", "d", "e"}}))
	if add["launch"] != true || !slices.Equal(as[[]string](add["pending"]), []string{"a", "b", "c", "d", "e"}) {
		t.Fatal(add)
	}
	next := obj(step(t, "downloadControl", object{"cmd": "scheduleNext", "pending": add["pending"], "ids": []string{"d", "b", "c", "e"}, "statuses": []string{"PAUSED", "COMPLETED", "DOWNLOADING", "FAILED"}}))
	if integer(next["index"]) != 0 || !slices.Equal(as[[]string](next["pending"]), []string{"e"}) {
		t.Fatal(next)
	}
	pause := obj(step(t, "downloadControl", object{"cmd": "schedulePause", "pending": next["pending"], "id": "d", "active": "d"}))
	if pause["cancel"] != true || len(list(pause, "pending")) != 1 {
		t.Fatal(pause)
	}
	state := object{"status": "DOWNLOADING", "resumeValidator": "v", "downloadedBytes": 300}
	taskFlow(object{"cmd": "reset", "task": state})
	if state["resumeValidator"] != nil || state["downloadedBytes"] != 0 {
		t.Fatal(state)
	}
}

func TestLyricDisplayGuards(t *testing.T) {
	if NotificationPoll(500, 500, true, true, true, true, false) != 3 || NotificationPoll(2499, 500, false, true, false, false, false) != 0 || NotificationPoll(2500, 500, false, true, false, true, true) != 6 || NotificationPoll(3000, 0, true, false, false, true, true) != 1 {
		t.Fatal("切歌和重试时机错误")
	}
	if ReassertLine(1100, 101, false, true) || !ReassertLine(1101, 101, false, true) || DesktopSource(true, true, true, false) != 0 || DesktopSource(true, false, false, false) != 3 {
		t.Fatal("不应覆盖既有精确歌词")
	}
	doc := object{"lines": []object{{"text": "测试", "timeMs": 1250, "timingKind": "LineSynchronized", "syllables": []object{{"text": "忽略"}}}}}
	out := obj(step(t, "lyricDisplay", object{"cmd": "overlay", "id": "new", "page": object{"songId": "old"}, "service": object{"songId": "new", "document": doc}}))
	line := obj(at(out, 0, "service", "lines"))
	if out["page"] != nil || integer(line["ms"]) != 1250 || line["syllables"] != nil {
		t.Fatal(out)
	}
}
func TestDraftProjectionAndStaleAI(t *testing.T) {
	draftDoc := object{"songId": "s", "baseline": "old", "input": []any{"新标题"}, "inputSources": []any{"a", "b"}}
	result := obj(draft(object{"cmd": "read", "doc": draftDoc}))
	if val(result, "keyword", "title") != "新标题" || val(result, "sources", "lyrics") != "b" {
		t.Fatal(result)
	}
	if reviewSession(object{"cmd": "complete", "expected": 3, "sequence": 2, "current": true}) != nil {
		t.Fatal("旧的匹配结果必须丢弃")
	}
}

func TestUploadStepRejectsChangedRemote(t *testing.T) {
	dir := t.TempDir()
	id := "00000000-0000-0000-0000-000000000002"
	source := filepath.Join(dir, "source")
	put := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(source, "original")
	original := get(pendingAudio(object{"cmd": "digest", "file": source}), "hash")
	put(source, "prepared")
	prep := pendingAudio(object{"cmd": "prepare", "directory": dir, "id": id, "file": source, "extension": "mp3", "task": object{"id": id, "title": "测试", "songId": "a", "originalHash": original}})
	if get(prep, "problem") != nil {
		t.Fatal(prep)
	}
	advance := func(phase string, tag any) object {
		return obj(pendingAudio(object{"cmd": "step", "directory": dir, "id": id, "tag": tag, "phase": phase}))
	}
	if advance("start", nil)["next"] != "head" || advance("head", nil)["next"] != "get" {
		t.Fatal("应先校验本地副本，再核对网盘文件")
	}
	probe := filepath.Join(dir, id, "remote.part")
	put(probe, "changed")
	if advance("get", "v")["problem"] == nil {
		t.Fatal("禁止覆盖已有改动")
	}
	put(probe, "original")
	if advance("get", nil)["problem"] == nil || advance("get", "v")["next"] != "write" {
		t.Fatal("条件写入需要有效版本")
	}
	if advance("write", "v")["next"] != "verify" || advance("verify", "v")["problem"] == nil {
		t.Fatal("远端内容未经确认")
	}
	put(probe, "prepared")
	if advance("verify", "v")["next"] != "done" || advance("get", nil)["next"] != "done" {
		t.Fatal("已保存的副本不需要重复写回")
	}
}

func TestHostRoutesCovered(t *testing.T) {
	names := map[string]bool{}
	for _, line := range contract.Routes {
		name := strings.Fields(line)[0]
		if names[name] {
			t.Fatal("重复命令", name)
		}
		names[name] = true
	}
	for path := range hostEndpoints {
		for _, verb := range []string{"GET", "POST", "android"} {
			for _, flag := range []bool{true, false} {
				result := obj(hostRoute(object{"path": path, "verb": verb, "android": verb == "android", "enabled": flag, "hasConfig": flag, "cleanup": flag, "operation": "pickDirectory"}))
				if result["error"] == nil && !names[val(result, "command")] {
					t.Fatal(path, result)
				}
			}
		}
	}
}

func TestQueueOrderAndActiveDeduplication(t *testing.T) {
	edit := obj(step(t, "queueEdit", object{"cmd": "start", "ids": []string{"a", "b", "z", "gone", "busy", "done"}, "queue": []any{
		object{"id": "z", "status": "WAITING"}, object{"id": "busy", "status": "DOWNLOADING"}, object{"id": "a", "status": "PAUSED"}, object{"id": "done", "status": "COMPLETED"}, object{"id": "b", "status": "FAILED"},
	}}))
	if !slices.Equal(as[[]string](edit["accepted"]), []string{"z", "a", "b"}) || len(obj(edit, "patches")) != 3 {
		t.Fatal(edit)
	}
	add := obj(step(t, "downloadControl", object{"cmd": "scheduleAdd", "pending": []string{"p", "p", "a"}, "requested": edit["accepted"], "starting": "a", "running": true}))
	if add["launch"] != false || !slices.Equal(as[[]string](add["pending"]), []string{"p", "z", "b"}) {
		t.Fatal(add)
	}
	retry := obj(step(t, "downloadControl", object{"cmd": "scheduleAdd", "pending": add["pending"], "requested": []string{"a"}, "running": true}))
	if retry["launch"] != false || !slices.Equal(as[[]string](retry["pending"]), []string{"p", "z", "b", "a"}) {
		t.Fatal(retry)
	}
}
