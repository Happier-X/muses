package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func checkLxEngine(t *testing.T, ctx context.Context) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/init" {
			if r.Method != http.MethodPost {
				t.Error("未按脚本要求使用 POST")
			}
			fmt.Fprint(w, `{"key":"kw"}`)
			return
		}
		if r.URL.Path == "/invalid" {
			fmt.Fprint(w, "throw new Error('测试脚本无效')")
			return
		}
		if r.URL.Path == "/original" {
			http.Redirect(w, r, "/1", 302)
			return
		}
		if r.URL.Path == "/2" {
			// 替换后比较 Go 预检和真实引擎的异步解压结果。
			fmt.Fprint(w, lxBufferScript)
			return
		}
		fmt.Fprintf(w, "/**\n * @name 本地测试\n * @version %s\n */\nlx.send('inited', { sources: { kw: { actions: ['musicUrl'], qualitys: ['320k'] } } });", r.URL.Path[1:])
	}))
	defer server.Close()
	// 同一个脚本分别在原生预检与真实宿主运行，不能由回退路径代替原生结果。
	source := lxToolsScript(t)
	info, err := inspectLxScript(ctx, source)
	if err != nil || info == nil {
		t.Fatal(info, err)
	}
	var host lxValidation
	if err := call(ctx, "/sources/lx-stage", map[string]string{"script": source}, &host); err != nil || host.Token == "" || !slices.Equal(host.Platforms, info.Platforms) {
		t.Fatal(host, info, err)
	}
	// 带写入语义的请求仍由完整宿主处理。
	post := fmt.Sprintf(`lx.request(%q,{method:"POST",body:"{}"},(err,res,body)=>{
 if(!err)lx.send("inited",{sources:{[body.key]:{}}})
 })`, server.URL+"/init")
	fallback, err := validateLxScript(ctx, post, "", "")
	if err != nil || fallback.Token == "" || !slices.Equal(fallback.Platforms, []string{"kw"}) {
		t.Fatal(fallback, err)
	}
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
	// 对照真实宿主，避免本地解析掩盖脚本注册或保存失败。
	live, err := lxRuntime(ctx, false)
	if err != nil || len(live) != 1 || live[0].ID != first.ID || !slices.Equal(live[0].Platforms, first.Platforms) || !slices.Equal(live[0].QualityKeys, first.QualityKeys) {
		t.Fatal(live, first, err)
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
	if err := changeLxScript(ctx, "/sources/lx-enabled", map[string]any{"id": first.ID, "enabled": false}, &lxChangeResult{}); err != nil {
		t.Fatal(err)
	}
	if _, err := importLxURL(ctx, server.URL+"/2", first.ID, "修改名称"); err != nil {
		t.Fatal(err)
	}
	scripts, err = loadLxScripts(ctx)
	if err != nil || len(scripts) != 1 || scripts[0].Enabled || scripts[0].Name != "修改名称" || scripts[0].Version != "2" || scripts[0].ID != first.ID {
		t.Fatal(scripts, err)
	}
	if err := changeLxScript(ctx, "/sources/lx-enabled", map[string]any{"id": first.ID, "enabled": true}, &lxChangeResult{}); err != nil {
		t.Fatal(err)
	}
	scripts, err = loadLxScripts(ctx)
	if err != nil || len(scripts) != 1 || !scripts[0].Enabled || len(scripts[0].Platforms) != 1 || scripts[0].Platforms[0] != "kw" || len(scripts[0].QualityKeys) != 1 || scripts[0].QualityKeys[0] != "320k" {
		t.Fatal(scripts, err)
	}
	live, err = lxRuntime(ctx, false)
	if err != nil || len(live) != 1 || live[0].ID != first.ID || live[0].LoadError != "" || !slices.Equal(live[0].Platforms, scripts[0].Platforms) || !slices.Equal(live[0].QualityKeys, scripts[0].QualityKeys) {
		t.Fatal(live, scripts, err)
	}
	if err := changeLxScript(ctx, "/sources/lx-delete", map[string]any{"id": first.ID}, &lxChangeResult{}); err != nil {
		t.Fatal(err)
	}
	if scripts, err = loadLxScripts(ctx); err != nil || len(scripts) != 0 {
		t.Fatal(scripts, err)
	}
}
