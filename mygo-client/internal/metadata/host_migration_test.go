package metadata

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPlayerCommandGuards(t *testing.T) {
	run := func(cmd string, args object) object {
		return obj(step(t, "playerCommand", object{"queue": []string{"a", "b"}, "current": "b", "method": "/player/" + cmd, "duration": 12500, "args": args}))
	}
	if run("queue-clear", object{"expected": []string{"b", "a"}})["error"] == nil {
		t.Fatal("队列顺序变化必须拒绝清空")
	}
	if run("queue-play", object{"index": 1, "songId": "a"})["error"] == nil {
		t.Fatal("旧下标")
	}
	if run("retry", object{"songId": "a"})["cmd"] != "state" {
		t.Fatal("切歌后不能重试旧曲目")
	}
	if integer(run("seek", object{"songId": "b", "positionMs": 999999})["position"]) != 12500 {
		t.Fatal("进度越界")
	}
	if run("seek", object{"songId": "a", "positionMs": 0})["error"] == nil {
		t.Fatal("切歌后不能跳转")
	}
	v := step(t, "mediaPlan", object{"cmd": "restore", "queue": []string{"c", "b", "a", "b"}, "local": []string{"a"}, "online": []string{"b"}})
	if !slices.Equal(as[[]string](v), []string{"b", "a", "b"}) {
		t.Fatal(v)
	}
	if LyricPoll(2000, 0, 1000, false, false) != 4 || LyricPoll(0, 0, 0, true, true) != 3 {
		t.Fatal("歌词刷新时机")
	}
	if OverlayPosition(-2, 9999, 500, 20, 320, 400) != 380 {
		t.Fatal("窗口边界")
	}
}
func TestHostRouteMethod(t *testing.T) {
	for _, p := range []string{"/library/download-enqueue", "/sources/lx-delete", "/settings/sync-storage", "/sources/webdav-credential"} {
		if get(step(t, "hostRoute", object{"path": p, "verb": "GET"}), "error") == nil {
			t.Fatal(p)
		}
	}
	for _, c := range []struct {
		android      bool
		verb, expect string
	}{{true, "", "downloadSnapshot"}, {false, "GET", "downloadSnapshot"}, {false, "POST", "downloads"}} {
		v := step(t, "hostRoute", object{"path": "/library/downloads", "android": c.android, "verb": c.verb})
		if get(v, "command") != c.expect {
			t.Fatal(v)
		}
	}
}
func TestHistorySelectionAndConflicts(t *testing.T) {
	v := step(t, "journalPlan", object{"cmd": "history", "rows": []object{{"id": "new", "saved": []bool{false, true}}, {"id": "new", "saved": []bool{true}}, {"id": "old", "saved": []bool{false}}}})
	rows := as[[]object](v)
	if len(rows) != 1 || !slices.Equal(as[[]int](rows[0]["confirmed"]), []int{1}) {
		t.Fatal(v)
	}
	v = step(t, "writePlan", object{"cmd": "journal", "keys": []string{"a", "b"}, "covers": object{"b": false}, "cancelled": true})
	if entries := v.([]any); len(entries) != 2 || get(entries[0], "written") != nil || get(entries[1], "written") != false {
		t.Fatal(v)
	}
	if step(t, "writePlan", object{"cmd": "journal", "results": []object{{"fileResult": object{"ok": false, "code": "file_changed"}}}}) != nil {
		t.Fatal("应还原上次撤销记录")
	}
	v = step(t, "writePlan", object{"cmd": "history", "entry": object{"fileSaved": true, "coverWritten": true}, "same": true, "expected": "x", "revision": "x", "current": true})
	if get(v, "error") == nil {
		t.Fatal("缺失封面快照禁止恢复")
	}
}
func TestDownloadAttemptBudget(t *testing.T) {
	var state any
	next := func(event, want string, args object) {
		t.Helper()
		args["event"] = event
		args["state"] = state
		state = step(t, "downloadAttempt", args)
		if get(state, "Next") != want {
			t.Fatal(state)
		}
	}
	next("start", "resolve", object{"keys": []string{"128k", "320k"}, "requested": "320k", "multi": true})
	for i := 0; i < 3; i++ {
		next("url", "fetch", object{"actual": "320k"})
		want := "resolve"
		if i == 2 {
			want = "alternatives"
		}
		next("unavailable", want, object{"truncated": true, "retry": true})
	}
	next("alternatives", "resolve", object{"count": 1})
	next("url", "resolve", object{"duplicate": true})
	if integer(get(state, "Level")) != 1 || integer(get(state, "Index")) != 0 {
		t.Fatal(state)
	}
	next("timeout", "resolve", object{})
	next("resolveError", "throw", object{})
}
func TestPendingAudioFailureCleanup(t *testing.T) {
	root := t.TempDir()
	id := "00000000-0000-0000-0000-000000000001"
	task := object{"id": id, "songId": "song", "title": "测试"}
	req := object{"cmd": "prepare", "directory": root, "file": filepath.Join(root, "audio"), "task": task, "id": id, "extension": "mp3"}
	if err := os.WriteFile(val(req, "file"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if e := os.Mkdir(filepath.Join(root, "tasks.json"), 0700); e != nil {
		t.Fatal(e)
	}
	if get(step(t, "pendingAudio", req), "problem") == nil {
		t.Fatal("清单不可读")
	}
	if _, err := os.Stat(filepath.Join(root, id)); !os.IsNotExist(err) {
		t.Fatal("意外写入")
	}
}
func TestStorageAndScanLimits(t *testing.T) {
	grant := func(path string) any {
		return step(t, "storagePlan", object{"cmd": "grant", "path": path, "primary": "/sdcard", "trees": []string{"primary:Music", "primary:Music/A"}})
	}
	if integer(get(grant("/sdcard/Music/A/歌"), "index")) != 1 || grant("/sdcard/Music2") != nil || grant("/sdcard/Music/../x") != nil {
		t.Fatal("目录授权边界")
	}
	if step(t, "httpPolicy", object{"cmd": "cover", "length": "4294967296", "limit": 1024}) != nil {
		t.Fatal("长度溢出")
	}
	if step(t, "httpPolicy", object{"cmd": "base", "raw": "https://a:b@host/path"}) != nil {
		t.Fatal("地址包含凭据")
	}
	v := step(t, "scanPlan", object{"cmd": "rows", "prefix": "/music/", "collection": "content://audio", "unknown": "?", "rows": [][]string{{"1", "a", "/music/a", "歌", "?", "专辑", "-1"}, {"2", "b", "/music2/b", "", "", "", "0"}}})
	if rows := v.([]any); len(rows) != 1 || get(rows[0], "storeArtist") != nil || !strings.HasSuffix(val(rows[0], "path"), "/1") {
		t.Fatal(v)
	}
}
