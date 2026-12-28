package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
	"muses/mygo-client/internal/contract"
)

func TestLxChangesWithoutEngine(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	handshake := filepath.Join(os.Getenv("LOCALAPPDATA"), "Muses", contract.EngineFile)
	if err := os.Remove(handshake); err != nil {
		t.Fatal(err)
	}
	old := ensureEngineFn
	t.Cleanup(func() { ensureEngineFn = old })
	ensureEngineFn = func(context.Context) error { t.Fatal("本地编辑不应启动引擎"); return nil }
	source := `/** @name 初始 */lx.send("inited",{sources:{kw:{}}})`
	draft, err := validateLxScript(ctx, source, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var result lxChangeResult
	save := map[string]any{"token": draft.Token, "name": "自定义"}
	if err = changeLxScript(ctx, "/sources/lx-import", save, &result); err != nil || result.Message == "" {
		t.Fatal(result, err)
	}
	if err = changeLxScript(ctx, "/sources/lx-import", save, &result); err == nil {
		t.Fatal("已消费的凭据不能复用")
	}
	rows, err := loadLxScripts(ctx)
	if err != nil || len(rows) != 1 || rows[0].Name != "自定义" || !rows[0].Enabled {
		t.Fatal(rows, err)
	}
	id := rows[0].ID
	if err = changeLxScript(ctx, "/sources/lx-rename", map[string]any{"id": id, "name": "新名称"}, &result); err != nil {
		t.Fatal(err)
	}
	if err = changeLxScript(ctx, "/sources/lx-enabled", map[string]any{"id": id, "enabled": false}, &result); err != nil {
		t.Fatal(err)
	}
	rows, err = loadLxScripts(ctx)
	if err != nil || len(rows) != 1 || rows[0].Enabled || rows[0].Name != "新名称" {
		t.Fatal(rows, err)
	}
	replacement, err := validateLxScript(ctx, strings.Replace(source, "kw", "tx", 1), "", id)
	if err != nil {
		t.Fatal(err)
	}
	if err = changeLxScript(ctx, "/sources/lx-import", map[string]any{"token": replacement.Token, "name": "新名称"}, &result); err != nil {
		t.Fatal(err)
	}
	rows, err = loadLxScripts(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != id || rows[0].Enabled {
		t.Fatal(rows, err)
	}
	if _, err = db.Exec("UPDATE songs SET sourceId=?,sourceType='ONLINE' WHERE id='x'", id); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TRIGGER stop_delete BEFORE DELETE ON sources BEGIN SELECT RAISE(ABORT,'无法删除'); END"); err != nil {
		t.Fatal(err)
	}
	remove := map[string]any{"id": id, "cleanup": true}
	if err = changeLxScript(ctx, "/sources/lx-delete", remove, &result); err == nil {
		t.Fatal("数据库拒绝删除却返回成功")
	}
	rows, err = loadLxScripts(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != id || rows[0].Enabled {
		t.Fatal(rows, err)
	}
	if err = changeLxScript(ctx, "/sources/lx-enabled", map[string]any{"id": id, "enabled": true}, &result); err != nil {
		t.Fatal(err)
	}
	rows, err = loadLxScripts(ctx)
	if err != nil || len(rows) != 1 || !slices.Equal(rows[0].Platforms, []string{"tx"}) {
		t.Fatal(rows, err)
	}
	if _, err = db.Exec("DROP TRIGGER stop_delete"); err != nil {
		t.Fatal(err)
	}
	if err = changeLxScript(ctx, "/sources/lx-delete", remove, &result); err != nil || !slices.Equal(result.SongIDs, []string{"x"}) {
		t.Fatal(result, err)
	}
	rows, err = loadLxScripts(ctx)
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	var count int
	if err = db.QueryRow("SELECT COUNT(*) FROM songs WHERE sourceId=?", id).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}

func TestLxChangeNoReplay(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	dir, err := lxDirectory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "o.js"), []byte("测试"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status     int
		err        error
		localWrite bool
	}{
		{401, nil, false}, {500, nil, false}, {0, context.DeadlineExceeded, false}, {0, io.ErrUnexpectedEOF, false}, {0, windows.WSAECONNREFUSED, true},
	} {
		calls := 0
		local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if tc.err != nil {
				return nil, tc.err
			}
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(`{"error":"拒绝操作"}`))}, nil
		})}
		var result lxChangeResult
		err = changeLxScript(ctx, "/sources/lx-enabled", map[string]any{"id": "o", "enabled": false}, &result)
		if calls != 1 || (err == nil) != tc.localWrite || lxMarker(filepath.Join(dir, "o.disabled")) != tc.localWrite {
			t.Fatal(tc, calls, result, err)
		}
	}

}
