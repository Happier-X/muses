package metadata

import (
	"bytes"
	"fmt"
	"muses/mygo-client/internal/contract"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDragAndTap(t *testing.T) {
	var g OverlayGesture
	touch := func(a int, x float32) int64 { return g.Touch(a, x, 0, 5, 10, 10, 20, 20, 100, 80) }
	if touch(0, 0)>>48 != contract.TouchBegin|contract.TouchForward || touch(2, 2)>>48 != contract.TouchForward || touch(1, 2)>>48 != contract.TouchEnd|contract.TouchForward {
		t.Fatal("轻触未转发")
	}
	touch(0, 0)
	v := touch(2, 120)
	if v>>48 != contract.TouchMove|contract.TouchCancel || v>>24&0xffffff != 80 || v&0xffffff != 10 {
		t.Fatal(v)
	}
	if touch(2, -120)>>48 != contract.TouchMove || touch(1, 0)>>48 != contract.TouchSave|contract.TouchEnd {
		t.Fatal("拖动结束状态异常")
	}
}
func TestCopyBlockResume(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source")
	tmp := ".muses-test.part"
	data := bytes.Repeat([]byte{4}, 4<<20+3)
	for path, b := range map[string][]byte{src: data, filepath.Join(dir, tmp): nil} {
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := object{"folder": dir, "source": src, "temporary": tmp, "offset": 0, "length": fmt.Sprint(len(data))}
	a := copyBlock(m)
	if get(a, "done") != false || get(copyBlock(m), "error") == nil {
		t.Fatal(a)
	}
	m["offset"] = fmt.Sprint(get(a, "offset"))
	if get(copyBlock(m), "done") != true {
		t.Fatal(m)
	}
	actual, err := os.ReadFile(filepath.Join(dir, tmp))
	if err != nil || !bytes.Equal(data, actual) {
		t.Fatal(err, len(actual))
	}
	m["temporary"] = "../" + tmp
	if get(copyBlock(m), "error") == nil {
		t.Fatal("接受了非法文件名")
	}
}
func TestBatchAndLookup(t *testing.T) {
	m := object{"operation": "start", "page": "queue", "queued": []any{"a"}}
	if get(batchIntent(m), "effect") != "match" {
		t.Fatal(m)
	}
	m["undoing"] = true
	if batchIntent(m) != nil {
		t.Fatal(m)
	}
	for android, want := range map[bool][]string{true: {"session", "catalog", "favorites", "history"}, false: {"library", "session", "favorites", "history", "catalog"}} {
		got := hostRoute(object{"cmd": "lookup", "android": android, "purpose": "download", "id": "online:x"}).([]string)
		if !slices.Equal(got, want) {
			t.Fatal(got)
		}
	}
}
func TestAttemptDedup(t *testing.T) {
	m := object{"event": "url", "state": attemptState{Multi: true, Levels: []string{"320k"}, Count: 2}, "url": "https://example.org/audio"}
	state := downloadAttempt(m).(attemptState)
	if state.Next != "fetch" || len(state.Current) != 64 {
		t.Fatal(state)
	}
	state.Fetched = []string{state.Current}
	m["state"] = state
	if got := downloadAttempt(m).(attemptState); got.Next == "fetch" || got.Index != 1 {
		t.Fatal(got)
	}
}

func TestScanSourceAndMerge(t *testing.T) {
	plan := scanPlan(object{"cmd": "origin", "source": "content://media/47", "display": "Song.live.mp3", "modified": "10", "length": "5", "song": "../outside"})
	if get(plan, "revision") != "10:5" || get(plan, "title") != "Song.live" || filepath.Base(val(plan, "cover")) != get(plan, "cover") {
		t.Fatal(plan)
	}
	local := scanPlan(object{"cmd": "origin", "source": "file:///music/a%20b.mp3"})
	if get(local, "path") != "/music/a b.mp3" {
		t.Fatal(local)
	}
	fields := scanPlan(object{"cmd": "merge", "standard": object{"title": "首选"}, "names": []any{"title", "lyrics", "lyrics", "lyrics", ""}, "values": []any{"备用", " ", "第一", "第二", "无效"}})
	if len(obj(fields)) != 2 || get(fields, "title") != "首选" || get(fields, "lyrics") != "第一" {
		t.Fatal(fields)
	}
	dir := t.TempDir()
	first, e := WriteCover(dir, "folder|file", "art", true)
	second, err := WriteCover(dir, fingerprint("folder|file"), "art", false)
	if e != nil || err != nil || first == "" || first != second {
		t.Fatal(first, second, e, err)
	}
	if _, err = WriteCover(dir, "none", "", false); err == nil {
		t.Fatal("不能提交空封面")
	}
}
func TestResolutionSteps(t *testing.T) {
	for _, v := range []struct {
		platforms    []any
		count, first int
	}{{nil, 0, 0}, {[]any{"other"}, 4, 0}, {[]any{"same"}, 5, -1}} {
		steps := lxRuntime(object{"cmd": "attempt", "platform": "same", "platforms": v.platforms}).([]object)
		if len(steps) != v.count {
			t.Fatal(steps)
		}
		for i, step := range steps {
			if step["index"] != i+v.first || step["timeout"].(int) <= 0 {
				t.Fatal(steps)
			}
		}
	}
}
func TestTransferFailurePolicy(t *testing.T) {
	m := object{"cmd": "copyStep", "plan": object{"types": []any{"audio", "image"}, "warnings": []any{"", "附加文件失败"}}, "failed": true, "index": 0}
	if get(storagePlan(m), "fatal") != true {
		t.Fatal(m)
	}
	m["index"] = 1
	if get(storagePlan(m), "warning") != "附加文件失败" {
		t.Fatal(m)
	}
	row := object{"transferredBytes": 10, "transferMessage": "旧"}
	taskFlow(object{"cmd": "upload", "task": row, "message": "新"})
	if row["transferredBytes"] != 10 || row["transferMessage"] != "新" {
		t.Fatal(row)
	}
	for name, ok := range map[string]bool{"muses-v1.2.3.apk": true, "muses-v1.2.3-mi.apk": true, "../muses-v1.2.3.apk": false, "muses-v1.2.3.apk.tmp": false} {
		if storagePlan(object{"cmd": "package", "name": name}) != ok {
			t.Fatal(name)
		}
	}
}
