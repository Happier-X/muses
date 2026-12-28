package main

import (
	"context"
	"errors"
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
		{`setTimeout(()=>{},1);lx.send("inited",{sources:{kw:{}}})`, false},
		{`try{lx.request("https://example.invalid",{})}catch(e){};lx.send("inited",{sources:{kw:{}}})`, false},
		{`lx.send("inited",{sources:{kw:{}}});throw new Error("错误")`, false},
	} {
		platforms, err := inspectLxScript(ctx, tc.source)
		if err != nil || (len(platforms) > 0) != tc.ok {
			t.Fatal(tc.source, platforms, err)
		}
	}
	stop, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	if _, err := inspectLxScript(stop, "while(true){}"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if names, err := inspectLxScript(ctx, `lx.send("inited",{sources:{kw:{}}})`); err != nil || len(names) != 1 {
		t.Fatal(names, err)
	}
}
