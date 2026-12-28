package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestLxAsyncInit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Tag") != "测试" {
			t.Error("缺少脚本请求头")
		}
		w.Header().Add("X-Reply", "ok")
		w.WriteHeader(429)
		fmt.Fprint(w, `{"name":"kw"}`)
	}))
	defer srv.Close()
	for _, source := range []string{
		`let n=0;const id=setInterval(()=>{if(++n===2){clearInterval(id);lx.send("inited",{sources:{kw:{}}})}},2)`,
		fmt.Sprintf(`lx.request(%q,{method:"HEAD",headers:{"X-Tag":"测试"}},(err,res,data)=>{
 if(!err && data==="" && res.headers["x-reply"]==="ok")lx.send("inited",{sources:{kw:{}}})
 })`, srv.URL),
		`Promise.resolve().then(()=>lx.send("inited",{sources:{kw:{}}}))`,
		`setTimeout(()=>lx.send("inited",{sources:{kw:{}}}),5)`,
		fmt.Sprintf(`lx.request(%q,{headers:{"X-Tag":"测试"}},(err,res,data)=>{
   if(!err&&res.statusCode===429&&res.headers["x-reply"]==="ok"&&res.body===data)
     setTimeout(()=>lx.send("inited",{sources:{[data.name]:{}}}),2)
  })`, srv.URL),
	} {
		info, err := inspectInstalledLxScript(t.Context(), source)
		if err != nil || info == nil || !slices.Equal(info.Platforms, []string{"kw"}) {
			t.Errorf("%s: %v %v", source, info, err)
		}
	}
}

func TestLxAsyncLimits(t *testing.T) {
	var calls atomic.Int32
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, errors.New("不应联网")
	})}
	for _, src := range []string{
		`lx.request("https://example.invalid",{method:"POST"})`,
		`lx.request("https://example.invalid",{});lx.request("https://example.invalid",{body:"x"})`,
		`lx.request("https://example.invalid",{form:{a:1}})`,
	} {
		if info, err := runLxInit(t.Context(), src, client); err != nil || info != nil {
			t.Fatal(info, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("不支持的请求不应发送")
	}
	if info, err := runLxInit(t.Context(), `for(let i=0;i<9;i++)setTimeout(()=>{},1000)`, client); err == nil || info != nil {
		t.Fatal(info, err)
	}
}

func TestLxAsyncCancel(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		close(stopped)
		return nil, r.Context().Err()
	})}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := runLxInit(ctx, `lx.request("https://example.invalid",{},()=>{});`, client)
		done <- err
	}()
	select {
	case <-started:
		cancel()
	case <-time.After(4 * time.Second):
		t.Fatal("未发起请求")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("取消未结束初始化")
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("仍有未结束的请求")
	}
}

func TestLxAsyncTimeout(t *testing.T) {
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	info, err := runLxInit(t.Context(), `
  const bad=setTimeout(()=>lx.send("inited",{sources:{bad:{}}}),1);
  clearTimeout(bad);
  lx.request("https://example.invalid",{timeout:30},err=>{
    if(err) lx.send("inited",{sources:{tx:{}}});
  });`, client)
	if err != nil || info == nil || !slices.Equal(info.Platforms, []string{"tx"}) {
		t.Fatal(info, err)
	}
}

func TestLxAsyncPreflightOffline(t *testing.T) {
	testRoomLibrary(t)
	prev := ensureEngineFn
	t.Cleanup(func() { ensureEngineFn = prev })
	ensureEngineFn = func(context.Context) error { t.Fatal("定时器初始化不应启动宿主"); return nil }
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer srv.Close()
	src := fmt.Sprintf(`setTimeout(()=>lx.request(%q,{},()=>{}),1)`, srv.URL)
	if info, err := inspectLxScript(t.Context(), src); err != nil || info != nil || calls.Load() != 0 {
		t.Fatal(info, err, calls.Load())
	}
	draft, err := validateLxScript(t.Context(), `setTimeout(()=>lx.send("inited",{sources:{tx:{}}}),1)`, "", "")
	if err != nil || draft.Token == "" || !slices.Equal(draft.Platforms, []string{"tx"}) {
		t.Fatal(draft, err)
	}
	catalogDispatch(t.Context(), []byte(`{"op":"sourceManager","cmd":"reset"}`), nil)
}
