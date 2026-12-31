package metadata

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWorkflowDispatchAndMerge(t *testing.T) {
	// 旧接口的 cover 是布尔值，工作流的字段类型独立。
	raw := Dispatch([]byte(`{"action":"workflow","stage":"mergeCandidate","cover":"url","song":{"id":"1","title":"原名"},"textFailed":true,"coverUrl":"new","previous":{"matchedTitle":"候选","editTitle":"手改","checkedFields":["title","artist"]}}`))
	var row object
	if !decode(raw, &row) || row["matchedTitle"] != "候选" || row["editTitle"] != "手改" || row["coverUrl"] != "new" || !slices.Equal(list(row, "checkedFields"), []any{"title"}) {
		t.Fatal(string(raw))
	}
	if !slices.Equal(list(row, "failedRequests"), []any{"text"}) {
		t.Fatal(row)
	}
}
func TestHistoryWithoutVerifiedCover(t *testing.T) {
	entry := object{"fileSaved": true, "coverWritten": true, "songBefore": object{"lyrics": "文字🎵"}}
	m := object{"entry": entry, "hasRevision": true}
	r := historyPreview(m)
	if r["blocker"] == nil || get(r, "before", "lyricsLength") != 4 {
		t.Fatal(r)
	}
	m["coverSize"] = 0
	if historyPreview(m)["blocker"] != nil {
		t.Fatal("已确认无图应允许恢复")
	}
	m["hasRevision"] = false
	if historyPreview(m)["blocker"] == nil {
		t.Fatal("缺少文件版本")
	}
}
func TestDownloadPreviewPolicy(t *testing.T) {
	for _, c := range []struct {
		actual, expected int64
		reject           bool
	}{
		{0, 180000, false}, {30000, 0, false}, {30000, 89999, false},
		{30000, 90000, true}, {89999, 120000, true}, {90000, 120000, false},
		{90000, 120001, true}, {120000, 120000, false},
	} {
		if IsTruncatedAudio(c.actual, c.expected) != c.reject ||
			(DownloadDurationFailure(c.actual, c.expected, "") != "") != c.reject {
			t.Errorf("试听判断不一致 %+v", c)
		}
	}
	ref := TrackURI("kw", `{"interval":"03:00"}`, "", "")
	if msg := DownloadDurationFailure(30000, 0, ref); !strings.Contains(msg, "30 秒，原曲 180 秒") {
		t.Fatal(msg)
	}
	if DownloadDurationFailure(30000, 45000, ref) != "" || DownloadDurationFailure(30000, 0, "无效引用") != "" {
		t.Fatal("已知短曲或时长未知的歌曲被误判")
	}
	if got := downloadWork(object{"cmd": "duration", "actual": json.Number("30000"), "reference": ref}); got != DownloadDurationFailure(30000, 180000, "") {
		t.Fatal("宿主与桌面端的时长判断不同", got)
	}
}

func TestTrackRoundTripAndDuration(t *testing.T) {
	info := `{"interval":"01:02:03"}`
	r := parseURI(TrackURI("kw", info, "源 +&%", "24 bit"))
	if r["musicInfoJson"] != info || r["sourceId"] != "源 +&%" || r["quality"] != "24 bit" {
		t.Fatal(r)
	}
	for input, want := range map[string]any{info: int64(3723000), `{"interval":"0:61","duration":92}`: int64(92000), `{"duration":9223372036854775807}`: nil} {
		if got := audioFlow(object{"cmd": "duration", "info": input}); got != want {
			t.Errorf("%s: %v", input, got)
		}
	}
}
func TestScriptDirectoryAndConcurrentEdit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "scripts")
	send := func(cmd, id, source string) string {
		data, _ := json.Marshal(object{"directory": dir, "cmd": cmd, "id": id, "source": source})
		return string(Scripts(data, dir))
	}
	if !strings.Contains(send("save", "../outside", "x"), "error") {
		t.Fatal("路径越界")
	}
	if strings.Contains(send("save", "local", "用户编辑"), "error") {
		t.Fatal("保存失败")
	}
	step := updateProgress{Next: "install", ID: "local", Expected: fingerprint("旧版"), Candidate: fingerprint("新版"), Matched: 1}
	data, _ := json.Marshal(object{"directory": dir, "cmd": "poll", "step": step, "raw": "新版"})
	var out object
	if !decode(Scripts(data, dir), &out) || get(out, "value", "refresh") != false {
		t.Fatal(out)
	}
	b, e := os.ReadFile(filepath.Join(dir, "local.js"))
	if e != nil || string(b) != "用户编辑" {
		t.Fatal(e)
	}
}
func TestAudioCacheCommitAndClear(t *testing.T) {
	dir := t.TempDir()
	send := func(cmd, file string) string {
		b, _ := json.Marshal(object{"cmd": cmd, "file": file, "url": "https://example.test/a.flac", "etag": "v1"})
		return string(AudioCache(b, dir))
	}
	if send("put", "../a") != "null" {
		t.Fatal("路径越界")
	}
	if err := os.WriteFile(filepath.Join(dir, "dav-1.tmp"), []byte("123"), 0600); err != nil {
		t.Fatal(err)
	}
	send("put", "dav-1.tmp")
	if send("size", "") != "3" || send("meta", "") != `["v1",""]` || send("get", "") == "null" {
		t.Fatal("缓存提交异常")
	}
	send("clear", "")
	if send("get", "") != "null" {
		t.Fatal("清理后仍可读取")
	}
}
