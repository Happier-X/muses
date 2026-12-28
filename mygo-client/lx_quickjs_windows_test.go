package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestNativeLxStage(t *testing.T) {
	testRoomLibrary(t)
	old := ensureEngineFn
	t.Cleanup(func() {
		ensureEngineFn = old
		catalogDispatch(context.Background(), []byte(`{"op":"sourceManager","cmd":"reset"}`), nil)
	})
	ensureEngineFn = func(context.Context) error { t.Fatal("同步声明不应启动宿主"); return nil }
	source := `/** @name 测试源 */
 const names = ["tx","kw"];
 const sources = Object.fromEntries(names.map(k => [k, {actions:["musicUrl"],qualitys:["320k"]}]));
 lx.send(lx.EVENT_NAMES.inited,{sources});`
	result, err := validateLxScript(t.Context(), source, "", "")
	if err != nil || result.Token == "" || result.Name != "测试源" || !slices.Equal(result.Platforms, []string{"kw", "tx"}) {
		t.Fatal(result, err)
	}
}

func TestNativeLxIsolation(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		source string
		ok     bool
	}{
		{`lx.send("inited",{Sources:{kw:{}}})`, false},
		{`lx.send("inited",{sources:{kw:null,tx:[]}})`, false},
		{`globalThis.secret=1;lx.send("inited",{sources:{kw:{}}})`, true},
		{`if(typeof secret!=="undefined")lx.send("inited",{sources:{kw:{}}})`, false},
		{`setTimeout(()=>{},1);lx.send("inited",{sources:{kw:{}}})`, true},
		{`try{lx.request("https://example.invalid",{})}catch(e){};lx.send("inited",{sources:{kw:{}}})`, false},
		{`lx.send("inited",{sources:{kw:{}}});throw new Error("错误")`, false},
	} {
		platforms, err := inspectLxScript(ctx, tc.source)
		if err != nil || (platforms != nil) != tc.ok {
			t.Fatal(tc.source, platforms, err)
		}
	}
	stop, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	if _, err := inspectLxScript(stop, "while(true){}"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if names, err := inspectLxScript(ctx, `lx.send("inited",{sources:{kw:{}}})`); err != nil || names == nil || len(names.Platforms) != 1 {
		t.Fatal(names, err)
	}
}

func TestNativeLxCatalog(t *testing.T) {
	testRoomLibrary(t)
	old := ensureEngineFn
	t.Cleanup(func() { ensureEngineFn = old })
	ensureEngineFn = func(context.Context) error { t.Fatal("读取列表不应启动引擎"); return nil }
	ctx := t.Context()
	dir, err := lxDirectory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"active.js": `/** @name 测试源 */
 lx.send("inited",{sources:{tx:{qualitys:["flac"]},kw:{qualitys:["320k","128k"]}}})`,
		"off.js": "throw Error()", "off.disabled": "",
	} {
		if err = os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := loadLxCatalog(ctx, nil)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	for _, r := range rows {
		if len(r.Platforms) != 0 || r.LoadError != "" {
			t.Fatal(r)
		}
	}
	rows, err = loadLxScripts(ctx)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	for _, r := range rows {
		if r.ID == "off" {
			if r.Enabled || r.LoadError != "" || len(r.Platforms) != 0 {
				t.Fatal(r)
			}
		} else if r.Name != "测试源" || !slices.Equal(r.Platforms, []string{"kw", "tx"}) || !slices.Equal(r.QualityKeys, []string{"320k", "128k", "flac"}) {
			t.Fatal(r)
		}
	}
}

func TestNativeLxCatalogRecovery(t *testing.T) {
	calls := 0
	fetch := func(ctx context.Context, builtins bool) ([]lxScript, error) {
		if builtins {
			t.Fatal("不应查询内置音源")
		}
		calls++
		if calls == 1 {
			return nil, errors.New("连接失败")
		}
		return []lxScript{{ID: "a", Platforms: []string{"tx"}}, {ID: "b", LoadError: "脚本无效"}}, nil
	}
	for pass := 1; pass <= 2; pass++ {
		describe := lxDescriber(t.Context(), fetch)
		a, b, local := lxScript{ID: "a"}, lxScript{ID: "b"}, lxScript{ID: "local"}
		for _, r := range []*lxScript{&a, &b} {
			if err := describe(r, `lx.utils.crypto.randomBytes(1);lx.send("inited",{sources:{kw:{}}})`); err != nil {
				t.Fatal(err)
			}
		}
		if err := describe(&local, `lx.send("inited",{sources:{kw:{}}})`); err != nil || local.LoadError != "" || !slices.Equal(local.Platforms, []string{"kw"}) {
			t.Fatal(local, err)
		}
		if calls != pass {
			t.Fatal(calls)
		}
		if pass == 1 && (a.LoadError == "" || b.LoadError == "") {
			t.Fatal(a, b)
		}
		if pass == 2 && (a.LoadError != "" || !slices.Equal(a.Platforms, []string{"tx"}) || b.LoadError != "脚本无效") {
			t.Fatal(a, b)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := lxDescriber(ctx, fetch)(&lxScript{}, ""); !errors.Is(err, context.Canceled) || calls != 2 {
		t.Fatal(err, calls)
	}
}
