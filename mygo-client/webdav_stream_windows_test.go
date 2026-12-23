package main

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestDAVCache(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	c := cacheForDAV("https://nas/test.meta")
	if filepath.Ext(c.file) != ".audio" || c.meta == c.file {
		t.Fatal(c)
	}
	save := func(c davCache, code int, r, data string, size int64) {
		res := &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(data)), ContentLength: size, Header: make(http.Header)}
		res.Header.Set("Content-Range", r)
		res.Header.Set("ETag", "v1")
		var w strings.Builder
		c.copy(context.Background(), &w, res)
		if w.String() != data {
			t.Fatal("播放数据丢失")
		}
	}
	save(c, 200, "", "", 0)
	save(c, 206, "bytes 1-3/4", "123", 3)
	save(c, 200, "", "123", 4)
	if _, err := os.Stat(c.file); !os.IsNotExist(err) {
		t.Fatal("不完整的缓存")
	}
	save(c, 206, "bytes 0-3/4", "0123", 4)
	data, _ := os.ReadFile(c.file)
	if tag, _, last := c.metadata(); tag != "v1" || last == 0 || string(data) != "0123" {
		t.Fatal(tag, last)
	}
	next := cacheForDAV("https://nas/song.MP3")
	save(next, 200, "", "xyz", 3)
	next.trim(3)
	for _, f := range []string{c.file, c.meta} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Fatal(f)
		}
	}
	if data, _ := os.ReadFile(next.file); string(data) != "xyz" {
		t.Fatal(next)
	}
}

func TestDAVStream(t *testing.T) {
	db, _ := testRoomLibrary(t)
	var mode atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("跨站重定向") }))
	defer other.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/A+B#%.mp3" {
			t.Error("文件路径转义错误", r.URL.Path)
		}
		if user, pw, ok := r.BasicAuth(); !ok || user != "test" || pw != "secret" {
			t.Error("认证信息错误")
			w.WriteHeader(401)
			return
		}
		switch mode.Load() {
		case 0:
			w.Header().Set("ETag", "v1")
		case 1:
			w.Header().Set("ETag", "v2")
		case 2:
			w.Header().Set("Last-Modified", "Wed, 21 Oct 2015 07:28:00 GMT")
		case 3:
			w.WriteHeader(401)
			return
		case 4:
			http.Redirect(w, r, other.URL, 302)
			return
		}
		if r.Header.Get("Range") == "bytes=1-2" {
			if r.Header.Get("If-Range") != "v1" {
				t.Error("缺少版本条件")
			}
			w.Header().Set("Content-Range", "bytes 1-2/4")
			w.WriteHeader(206)
			io.WriteString(w, "bc")
			return
		}
		w.Header().Set("Content-Length", "4")
		if r.Method == "GET" {
			io.WriteString(w, "abcd")
		}
	}))
	defer upstream.Close()
	saveTestDAVPassword(t)
	if _, err := db.Exec("UPDATE sources SET url=?,username='test',path='/' WHERE id='w'", upstream.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE songs SET sourceType='WEBDAV',sourceId='w',path=? WHERE id='a'", upstream.URL+"/A+B#%.mp3"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	item, err := loadPlaybackSource(ctx, "a")
	if err != nil || item.stream == nil {
		t.Fatal(err, item.Location.Kind)
	}
	s := item.stream
	defer s.close()
	endpoint := item.Location.URL
	if !strings.HasPrefix(endpoint, "http://127.0.0.1:") {
		t.Fatal("回环地址错误")
	}
	req, _ := http.NewRequest("GET", endpoint, nil)
	req.Header.Set("Range", "bytes=1-2")
	req.Header.Set("If-Range", "v1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 206 || string(data) != "bc" {
		t.Fatal(res.StatusCode)
	}
	file, remove := s.tagFile(ctx)
	data, _ = os.ReadFile(file)
	remove()
	if _, err := os.Stat(file); !os.IsNotExist(err) || string(data) != "abcd" {
		t.Fatal("标签临时文件")
	}
	get := func() int {
		w := httptest.NewRecorder()
		s.serve(w, httptest.NewRequest("GET", s.token, nil))
		return w.Code
	}
	if get() != 200 || !s.validated(ctx) {
		t.Fatal("完整缓存未命中")
	}
	for _, state := range []int32{1, 5, 2, 3} {
		mode.Store(state)
		if s.validated(ctx) {
			t.Fatal("错误复用", state)
		}
	}
	if get() != 401 || s.status.Load() != 401 {
		t.Fatal("未识别认证错误")
	}
	mode.Store(4)
	if get() != 302 {
		t.Fatal("重定向")
	}
	mode.Store(2)
	if get() != 200 || !s.validated(ctx) {
		t.Fatal("修改时间和长度不匹配")
	}
	s.close()
	if resp, err := http.Get(endpoint); err == nil {
		resp.Body.Close()
		t.Fatal("旧地址仍可用")
	}
}

func saveTestDAVPassword(t *testing.T) {
	t.Helper()
	b := []byte("secret")
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		t.Fatal(err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	writePersonal(t, map[string]any{"credential.w": base64.StdEncoding.EncodeToString(append([]byte{1}, unsafe.Slice(out.Data, out.Size)...))})
}
