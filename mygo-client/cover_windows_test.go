package main

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestLoadCoverReadsLocalFile(t *testing.T) {
	db, _ := testRoomLibrary(t)
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("本地封面不应请求 %s", r.URL.Path)
		return nil, nil
	})}
	dir := t.TempDir()
	file := filepath.Join(dir, "封面 one.png")
	want := []byte("local-cover-bytes")
	if err := os.WriteFile(file, want, 0o600); err != nil {
		t.Fatal(err)
	}
	for i, uri := range []string{file, "file:///" + filepath.ToSlash(file)} {
		id := "cover" + strconv.Itoa(i)
		if _, err := db.Exec(`INSERT INTO songs(id,sourceId,sourceType,path,title,durationMs,durationSec,tagsVersion,missing,coverUri)
 VALUES(?,'l','LOCAL','a.mp3','歌',1,0,1,0,?)`, id, uri); err != nil {
			t.Fatal(err)
		}
		data, err := loadCover(t.Context(), id)
		if err != nil || !bytes.Equal(data, want) {
			t.Fatalf("封面读取不正确 %s: %q %v", uri, data, err)
		}
	}
}

func TestLoadCoverFallsBackToService(t *testing.T) {
	testRoomLibrary(t)
	called := 0
	want := []byte("remote-cover")
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		called++
		if r.URL.Path != "/cover" {
			t.Fatalf("意外请求 %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(want))}, nil
	})}
	// 夹具中的 a 有封面地址但文件不存在；download: 前缀与未知曲目都直接交给原服务。
	for _, id := range []string{"a", "download:1", "不存在"} {
		data, err := loadCover(t.Context(), id)
		if err != nil || !bytes.Equal(data, want) {
			t.Fatalf("%s: %q %v", id, data, err)
		}
	}
	if called != 3 {
		t.Fatal("回退次数不正确", called)
	}
}
