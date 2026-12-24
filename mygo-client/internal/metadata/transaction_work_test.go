package metadata

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTagTransactionProtectsOriginal(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "测试.flac")
	write := func(path, data string) {
		t.Helper()
		if e := os.WriteFile(path, []byte(data), 0600); e != nil {
			t.Fatal(e)
		}
	}
	check := func(want string) {
		t.Helper()
		b, e := os.ReadFile(file)
		if e != nil || string(b) != want {
			t.Fatalf("原文件 %q %v", b, e)
		}
	}
	write(file, "original")
	stage := func() object {
		p := obj(tagTransaction(object{"cmd": "stage", "file": file}))
		if p["revision"] == nil || filepath.Ext(val(p, "path")) != ".flac" {
			t.Fatal(p)
		}
		return object{"cmd": "commit", "file": file, "staged": p["path"], "expected": p["revision"], "fallback": true}
	}
	cmd := stage()
	write(val(cmd, "staged"), "new")
	write(file, "external")
	if get(tagTransaction(cmd), "code") != "file_changed" {
		t.Fatal("应拒绝覆盖外部修改")
	}
	check("external")
	if get(tagTransaction(object{"cmd": "stage", "file": file, "expected": cmd["expected"]}), "failure", "code") != "review_changed" {
		t.Fatal("应重新审核")
	}
	cmd = stage()
	write(val(cmd, "staged"), "")
	if tagTransaction(cmd) == nil {
		t.Fatal("不允许空副本")
	}
	check("external")
	write(val(cmd, "staged"), "new")
	if result := tagTransaction(cmd); result != nil {
		t.Fatal(result)
	}
	check("new")
	if files, _ := filepath.Glob(filepath.Join(dir, ".muses-backup-*")); len(files) != 0 {
		t.Fatal(files)
	}
}

func TestWriteSteps(t *testing.T) {
	if get(writeRun(object{"cmd": "snapshot", "before": "a", "after": "b"}), "error") == nil {
		t.Fatal("快照版本变化")
	}
	if get(writeRun(object{"cmd": "snapshot", "known": true, "bytes": true, "fields": []any{"title"}}), "save") != false {
		t.Fatal("未选封面")
	}
	if get(downloadWork(object{"cmd": "prepare", "task": object{"localAudioPath": "cached", "actualQualityLabel": "无损"}}), "rate") != false {
		t.Fatal("缓存音质")
	}
	if get(downloadWork(object{"cmd": "prepare", "task": object{}}), "error") == nil {
		t.Fatal("无效曲目")
	}
}

func TestLocalFolder(t *testing.T) {
	const authority = "com.android.externalstorage.documents"
	for _, c := range []struct {
		authority, tree string
		want            any
	}{
		{authority, "PRIMARY:Music/中文", "/sdcard/Music/中文"},
		{authority, "ACBD-1234:", "/storage/ACBD-1234"},
		{authority, "raw:/data", nil}, {authority, "primary:Music/../secret", nil},
		{"other", "primary:Music", nil}, {authority, "../card:Music", nil},
	} {
		got := storagePlan(object{"cmd": "folder", "authority": c.authority, "tree": c.tree, "primary": "/sdcard/"})
		if got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}
func TestFocusSize(t *testing.T) {
	for _, c := range [][4]int{{0, -1, 128, 128}, {80, 32, 80, 32}, {512, 256, 128, 64}, {1, 1024, 1, 128}} {
		if w, h := FocusSize(c[0], c[1]); w != c[2] || h != c[3] {
			t.Errorf("%v: %dx%d", c, w, h)
		}
	}
}
func TestReviewSaved(t *testing.T) {
	got := obj(reviewControl(object{"cmd": "saved", "id": "a", "items": []any{"a", "b", "a"}, "failed": []any{"a"}, "missing": []any{"b", "a"}}))
	retained := got["retained"].([]int)
	missing := got["missing"].([]string)
	if got["clear"] != true || len(retained) != 1 || retained[0] != 1 || len(missing) != 1 || missing[0] != "b" {
		t.Fatal(got)
	}
}
