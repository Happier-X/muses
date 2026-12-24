package transfer

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestUploadRedirectBoundary(t *testing.T) {
	var leaked atomic.Bool
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Store(true) }))
	defer external.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cross":
			http.Redirect(w, r, external.URL, 307)
		case "/same":
			http.Redirect(w, r, "/target", 307)
		case "/target":
			b, _ := io.ReadAll(r.Body)
			if r.Method != "PUT" || string(b) != "audio" || r.Header.Get("Authorization") != "Basic test" || r.Header.Get("If-None-Match") != "*" {
				t.Error("重定向丢失上传条件")
			}
			w.WriteHeader(201)
		}
	}))
	defer srv.Close()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err = root.WriteFile("a", []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	u := uploader{uploadOptions: uploadOptions{Authorization: "Basic test"}, root: root, path: "a", size: 5}
	for path, status := range map[string]int{"/cross": 307, "/same": 201} {
		res, err := u.send(context.Background(), "PUT", remote{uri: srv.URL + path}, strings.NewReader("audio"))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != status || leaked.Load() {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := u.send(ctx, "PUT", remote{uri: srv.URL + "/same"}, strings.NewReader("audio")); err == nil {
		t.Fatal("已取消的上传仍然执行")
	}
}
