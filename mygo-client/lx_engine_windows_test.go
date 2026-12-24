package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func checkLxEngine(t *testing.T, ctx context.Context) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/invalid" {
			fmt.Fprint(w, "throw new Error('测试脚本无效')")
			return
		}
		if r.URL.Path == "/original" {
			http.Redirect(w, r, "/1", 302)
			return
		}
		fmt.Fprintf(w, "/**\n * @name 本地测试\n * @version %s\n */\nlx.send('inited', { sources: { kw: { actions: ['musicUrl'], qualitys: ['320k'] } } });", r.URL.Path[1:])
	}))
	defer server.Close()
	original := server.URL + "/original"
	if _, err := importLxURL(ctx, original, "", ""); err != nil {
		t.Fatal(err)
	}
	scripts, err := loadLxScripts(ctx)
	if err != nil || len(scripts) != 1 {
		t.Fatal(scripts, err)
	}
	first := scripts[0]
	if first.Name != "本地测试" || first.Version != "1" || !first.Enabled || len(first.Platforms) != 1 || first.Platforms[0] != "kw" {
		t.Fatal(first)
	}
	if len(first.QualityKeys) != 1 || first.QualityKeys[0] != "320k" {
		t.Fatal(first)
	}
	details, err := readLxEditDetails(ctx, first.ID)
	if err != nil || details.URL != original || details.Name != first.Name {
		t.Fatal(details, err)
	}
	if _, err := importLxURL(ctx, server.URL+"/invalid", first.ID, "不应写入"); err == nil {
		t.Fatal("错误的脚本通过了运行时校验")
	}
	if after, err := readLxEditDetails(ctx, first.ID); err != nil || after != details {
		t.Fatal(after, err)
	}
	if err := call(ctx, "/sources/lx-enabled", map[string]any{"id": first.ID, "enabled": false}, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	if _, err := importLxURL(ctx, server.URL+"/2", first.ID, "修改名称"); err != nil {
		t.Fatal(err)
	}
	scripts, err = loadLxScripts(ctx)
	if err != nil || len(scripts) != 1 || scripts[0].Enabled || scripts[0].Name != "修改名称" || scripts[0].Version != "2" || scripts[0].ID != first.ID {
		t.Fatal(scripts, err)
	}
	if err := call(ctx, "/sources/lx-delete", map[string]string{"id": first.ID}, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	if scripts, err = loadLxScripts(ctx); err != nil || len(scripts) != 0 {
		t.Fatal(scripts, err)
	}
}
