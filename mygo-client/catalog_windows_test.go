package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogCallback(t *testing.T) {
	calls := 0
	handler := catalogHandler("secret", func(ctx context.Context, r providerRequest) (providerPage, error) {
		calls++
		return providerPage{Songs: []catalogSong{{Platform: r.Platform, Name: "乙", Artist: "甲", SongID: "42"}}}, nil
	})
	for _, tc := range []struct {
		method, path, token string
		status              int
	}{
		{"GET", "/catalog", "secret", 404},
		{"POST", "/catalog", "bad", 404},
		{"POST", "/other", "secret", 404},
		{"POST", "/catalog", "secret", 200},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"op":"candidates","platform":"kw","platforms":["wy"],"musicInfoJson":"{\"artist\":\"甲\",\"name\":\"乙\"}"}`))
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status || tc.status == 200 && !strings.Contains(w.Body.String(), `"songId":"42"`) {
			t.Error(w.Code, w.Body)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestCatalogWorkflowCallback(t *testing.T) {
	// 元数据允许超过普通请求的上限，播放位置不能被转换成浮点数。
	input := `{"op":"metadata","action":"workflow","stage":"sessionPlan","cmd":"queue","items":["甲","乙"],"id":"乙","position":9007199254740993}`
	r := httptest.NewRequest(http.MethodPost, "/catalog", strings.NewReader(input+strings.Repeat(" ", 1<<20)))
	r.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	catalogHandler("secret", nil).ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Body.String() != `{"index":1,"position":9007199254740993}` {
		t.Fatalf("播放队列请求返回 %d %s", w.Code, w.Body)
	}
}

func TestDownloadCallback(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	dir := transferDirectory()
	if err := os.MkdirAll(filepath.Join(dir, "track"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "track", "audio.part")
	if err := os.WriteFile(path, []byte("ID3"), 0600); err != nil {
		t.Fatal(err)
	}
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=3-" {
			t.Error("没有请求续传")
		}
		w.Header().Set("Content-Range", "bytes 3-5/6")
		w.WriteHeader(206)
		w.Write([]byte("xyz"))
	}))
	defer source.Close()
	handler := catalogHandler("secret", nil)
	type result struct {
		Done             bool
		Error, Extension string
		Bytes            int64
	}
	call := func(action, directory string) result {
		data, _ := json.Marshal(map[string]string{"op": "transferAudio", "action": action, "id": "download", "url": source.URL, "directory": directory, "task": "track", "validator": "\"tag\""})
		r := httptest.NewRequest("POST", "/catalog", strings.NewReader(string(data)))
		r.Header.Set("Authorization", "Bearer secret")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		var state result
		if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	if s := call("start", t.TempDir()); s.Error == "" {
		t.Fatal("不应写入其他目录")
	}
	s := call("start", dir)
	for i := 0; i < 15 && !s.Done; i++ {
		s = call("poll", dir)
	}
	b, err := os.ReadFile(path)
	if !s.Done || s.Error != "" || s.Extension != "mp3" || s.Bytes != 6 || err != nil || string(b) != "ID3xyz" {
		t.Fatal(s, string(b), err)
	}
}
