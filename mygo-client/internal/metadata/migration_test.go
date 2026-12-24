package metadata

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

func step(t *testing.T, stage string, m object) any {
	t.Helper()
	m["stage"] = stage
	m["action"] = "workflow"
	b, e := json.Marshal(m)
	if e != nil {
		t.Fatal(e)
	}
	var v any
	if !decode(Dispatch(b), &v) {
		t.Fatalf("%s: 响应无法解析", stage)
	}
	return v
}
func TestQueueTransitionAndConflict(t *testing.T) {
	rows := []any{object{"id": "a", "status": "UPLOADING", "active": true, "local": true, "webdav": true}, object{"id": "b", "status": "METADATA", "active": true}, object{"id": "c", "status": "FAILED"}}
	m := object{"queue": rows, "cmd": "recover"}
	patches := obj(step(t, "queue", m))
	if len(patches) != 2 || val(patches, "a", "status") != "PENDING_UPLOAD" || val(patches, "b", "status") != "PAUSED" {
		t.Fatal(patches)
	}
	m["cmd"], m["ids"], m["expected"] = "start", []string{"a", "b", "c"}, object{"c": "WAITING"}
	if len(obj(step(t, "queue", m))) != 0 {
		t.Fatal("过期队列不应启动")
	}
	m["cmd"], m["id"] = "configure", "c"
	if len(obj(step(t, "queue", m))) != 0 {
		t.Fatal("正在调度的任务不能重新配置")
	}
}
func TestWebDavBoundaries(t *testing.T) {
	server := "https://cloud.test/user"
	for _, path := range []string{"https://other.test/user/a", "https://cloud.test/users/a", "https://cloud.test/user/%2e%2e/x", "../x", "http://cloud.test/user/x"} {
		if got := step(t, "dav", object{"cmd": "target", "server": server, "path": path}); got != nil {
			t.Fatal(path, got)
		}
	}
	got := step(t, "dav", object{"cmd": "target", "server": server, "path": "https://cloud.test/user/a%20b.flac"})
	if val(got, "url") != "https://cloud.test/user/a%20b.flac" || val(got, "extension") != ".flac" {
		t.Fatal(got)
	}
	if got := step(t, "dav", object{"cmd": "account", "servers": []string{server, server + "/sub"}, "url": server + "/sub/a"}); integer(got) != 1 {
		t.Fatal(got)
	}
}
func TestTagCacheNeedsCompleteHeader(t *testing.T) {
	root, e := os.OpenRoot(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	r := tagRequest{URL: "https://cloud.test/音乐.mp3?x=y", ETag: "v1", Cmd: "commit", File: "probe1.tmp"}
	data := []byte("ID3\x04\x00\x00\x00\x00\x01\x00")
	if e = root.WriteFile(r.File, data, 0600); e != nil {
		t.Fatal(e)
	}
	if out, e := r.perform(root); e != nil || out["expand"] != true || out["end"] != int64(137) {
		t.Fatal(out, e)
	}
	if e = root.WriteFile(r.File, append(data, make([]byte, 128)...), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = r.perform(root); e != nil {
		t.Fatal(e)
	}
	r.Cmd = "check"
	if out, e := r.perform(root); e != nil || out["hit"] != true {
		t.Fatal(out, e)
	}
	r.ETag = "v2"
	if out, e := r.perform(root); e != nil || out["hit"] == true {
		t.Fatal(out, e)
	}
	r.Cmd = "commit"
	r.File = "../audio"
	if _, e = r.perform(root); e == nil {
		t.Fatal("拒绝无效的缓存路径")
	}
}
func TestReviewCommandGuards(t *testing.T) {
	body := object{"revision": 9007199254740993, "action": "apply"}
	m := object{"body": body, "state": "review", "revision": 9007199254740992}
	if val(step(t, "reviewCommand", m), "error") == "" {
		t.Fatal("旧的审核版本未拦截")
	}
	body["revision"] = m["revision"]
	m["matching"] = true
	if !strings.Contains(val(step(t, "reviewCommand", m), "error"), "AI") {
		t.Fatal("等待 AI 时禁止写回")
	}
	body["action"] = "editFields"
	body["title"] = " 新标题 "
	m["review"] = object{"checkedFields": []string{}}
	if val(step(t, "reviewCommand", m), "next", "editTitle") != "新标题" {
		t.Fatal("批量编辑未生效")
	}
}
func TestRoutingPriorityAndRetries(t *testing.T) {
	m := object{"cmd": "engines", "platform": "wy", "requested": "320k", "keys": []string{"128k", "320k", "flac"}, "declarations": []any{
		object{"actions": []string{"musicUrl"}, "qualitys": []string{"128k", "flac"}},
		object{"actions": []string{"musicUrl"}, "qualitys": []string{"320k", "128k"}}}}
	result := as[[][]int](step(t, "routing", m))
	if len(result) != 2 || !slices.Equal(result[0], []int{1, 1}) || !slices.Equal(result[1], []int{0, 0, 1}) {
		t.Fatal(result)
	}
	for i := range 3 {
		decision := step(t, "routing", object{"cmd": "retry", "attempt": i, "preview": true, "canRetry": true})
		if (decision == "repeat") != (i < 2) {
			t.Fatal(i, decision)
		}
	}
}
func TestSettingsAndBackoff(t *testing.T) {
	if val(step(t, "settings", object{"key": "notificationLyrics", "value": true}), "error") == "" {
		t.Fatal("非安卓平台通知设置")
	}
	if v := get(step(t, "settings", object{"key": "desktopFontSize", "value": 999}), "value"); integer(v) != 40 {
		t.Fatal(v)
	}
	if v := step(t, "transport", object{"cmd": "retry", "status": 429, "header": "1234567"}); integer(v) != 8000 {
		t.Fatal(v)
	}
	if v := step(t, "transport", object{"cmd": "retry", "status": 429, "attempt": 1}); v != nil {
		t.Fatal(v)
	}
}

func TestSyncPlanProtectsChanges(t *testing.T) {
	run := func(m object) any { return step(t, "syncPlan", m) }
	if run(object{"cmd": "save", "config": object{"username": "other"}, "previous": object{"username": "me"}}) != nil {
		t.Fatal("不允许复用其他账户凭据")
	}
	m := object{"cmd": "apply", "baseline": strings.Repeat("a", 64), "selection": object{"sources": true}, "scripts": []string{"builtin", "custom"}, "builtins": []string{"builtin"}}
	if ids := list(run(m), "scripts"); len(ids) != 1 || ids[0] != "custom" {
		t.Fatal(ids)
	}
	m["scripts"] = []string{"../bad"}
	if run(m) != nil {
		t.Fatal("非法音源编号")
	}
	m["baseline"] = "bad"
	m["scripts"] = []string{}
	if run(m) != nil {
		t.Fatal("非法基线")
	}
	patch := obj(run(object{"cmd": "preferences", "before": object{"download_quality": "320k"}, "current": object{"download_quality": "flac"}, "values": object{"download_quality": "128k", "online_preferred_quality": true, "notification_lyrics_enabled": false, "unknown": true}}))
	if len(patch) != 1 || patch["notification_lyrics_enabled"] != false {
		t.Fatal(patch)
	}
}
func TestFavoriteCommitAndDuplicate(t *testing.T) {
	m := object{"cmd": "commitFavorite", "revision": "r", "count": 3}
	request := object{"revision": "old", "liked": false, "replace": []int{1, 1}}
	m["request"] = request
	if get(step(t, "queue", m), "committed") != false {
		t.Fatal("旧版本不能覆盖收藏")
	}
	request["revision"] = "r"
	v := step(t, "queue", m)
	if get(v, "committed") != true || !slices.Equal(as[[]int](get(v, "keep")), []int{0, 2}) {
		t.Fatal(v)
	}
	request["replace"] = []int{3}
	if step(t, "queue", m) != nil {
		t.Fatal("越界收藏")
	}
	request["replace"] = []int{}
	if get(step(t, "queue", m), "committed") != true {
		t.Fatal("新增收藏失败")
	}
	v = step(t, "queue", object{"cmd": "duplicate", "existing": []string{"1", "2", "3", "4", "5", "6"}})
	if integer(get(v, "count")) != 6 || len(list(v, "songIds")) != 5 {
		t.Fatal(v)
	}
}
func TestSingleSnapshotState(t *testing.T) {
	m := object{"page": "empty", "reason": "暂无匹配", "sources": object{"metadata": "GD", "lyrics": "ALL"}, "keyword": object{"title": "查找"}, "decision": object{"text": object{"index": 0, "reason": "匹配"}}}
	v := step(t, "reviewSnapshot", m)
	if get(v, "metadataSource") != "gdstudio" || get(v, "emptyReason") != "未找到候选" || get(v, "ai", "textReason") != "匹配" || get(v, "titleQuery") != "查找" {
		t.Fatal(v)
	}
	m["page"] = "review"
	m["state"] = object{"lyrics": object{"items": []object{{"source": "wy"}}}}
	m["previews"] = []object{{"snippet": "歌词"}}
	v = step(t, "reviewSnapshot", m)
	if rows := list(v, "lyrics"); len(rows) != 1 || get(rows[0], "source") != "wy" {
		t.Fatal(v)
	}
}
