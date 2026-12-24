package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"muses/mygo-client/internal/contract"
	meta "muses/mygo-client/internal/metadata"
)

type rejectWrite struct{ hostSourceStore }

func (rejectWrite) WriteSource(string, *contract.Source) error {
	return errors.New("模拟写库失败")
}

func TestScriptLibraryCommit(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "lxscripts")
	db := hostSourceStore{t.Context(), filepath.Join(dir, "muses.db")}
	var store meta.SourceManager
	var backend meta.SourceStore = db
	call := func(cmd string, m map[string]any) map[string]any {
		t.Helper()
		m["cmd"] = cmd
		b, _ := json.Marshal(m)
		var out map[string]any
		if err := json.Unmarshal(store.Handle(b, root, backend), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	stage := func(id, script string) any {
		p := call("stage", map[string]any{"id": id, "name": "音源", "script": script, "platforms": []string{"kw"}})
		if p["token"] == nil {
			t.Fatal(p)
		}
		return p["token"]
	}
	save := func(token any) map[string]any { return call("save", map[string]any{"token": token}) }
	token := stage("", "original")
	if save("bad")["error"] == nil || save(token)["message"] != "已导入「音源」" || save(token)["error"] == nil {
		t.Fatal("校验凭证失效处理异常")
	}
	files, _ := filepath.Glob(filepath.Join(root, "*.js"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	id := filepath.Base(files[0])
	id = id[:len(id)-3]
	src, err := db.ReadSource(id)
	if err != nil || src == nil || src.Name != "音源" || src.Type != "ONLINE" {
		t.Fatal(src, err)
	}
	if call("toggle", map[string]any{"id": id, "enabled": false})["error"] != nil {
		t.Fatal("停用失败")
	}
	token = stage(id, "replacement")
	backend = rejectWrite{db}
	if save(token)["error"] == nil {
		t.Fatal("数据库错误被忽略")
	}
	if b, _ := os.ReadFile(files[0]); string(b) != "original" {
		t.Fatal("脚本未恢复")
	}
	if _, err = os.Stat(filepath.Join(root, id+".disabled")); err != nil {
		t.Fatal("禁用状态未还原")
	}
	backend = db
	if err = os.WriteFile(files[0], []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if save(token)["error"] == nil {
		t.Fatal("未检测并发编辑")
	}
	if call("rename", map[string]any{"id": id, "name": "重命名"})["error"] != nil {
		t.Fatal("改名失败")
	}
	if call("remove", map[string]any{"id": id})["message"] != "已删除「重命名」" {
		t.Fatal("删除失败")
	}
	if src, err = db.ReadSource(id); src != nil || err != nil {
		t.Fatal(src, err)
	}
	if _, err = os.Stat(files[0]); !os.IsNotExist(err) {
		t.Fatal("文件未删除")
	}
}
