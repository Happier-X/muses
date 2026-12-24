package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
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

func TestCoverWithoutEngine(t *testing.T) {
	db, _ := testRoomLibrary(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte(r.URL.Path))
	}))
	defer server.Close()
	writePersonal(t, map[string]any{
		"download_queue_v1": fmt.Sprintf(`[{"id":"1","track":{"coverUri":"%s/download"}},{"id":"2","track":{"coverUri":"file:///ignored"}}]`, server.URL),
		"recent_plays":      fmt.Sprintf(`{"entries":[{"songId":"z","coverUri":"%s/history","playedAt":"4102444800000"}]}`, server.URL),
	})
	if _, err := db.Exec("UPDATE songs SET coverUri=? WHERE id='a'", server.URL+"/remote"); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"download:1": "/download", "download:2": "", "z": "/history", "a": "/remote", "不存在": ""} {
		data, err := loadCover(t.Context(), id)
		if err != nil || string(data) != want {
			t.Fatal(id, string(data), err)
		}
	}
}
