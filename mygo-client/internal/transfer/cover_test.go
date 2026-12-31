package transfer

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCoverTransfer(t *testing.T) {
	const picture = "\x89PNG\r\n\x1a\n测试封面"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/large":
			w.Header().Set("Content-Length", fmt.Sprint(CoverLimit+1))
		case "/chunked":
			w.(http.Flusher).Flush()
			fmt.Fprint(w, picture)
			w.Write(make([]byte, CoverLimit))
		case "/short":
			w.Header().Set("Content-Length", "300")
			fmt.Fprint(w, picture)
		case "/slow":
			fmt.Fprint(w, picture)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "/good":
			fmt.Fprint(w, picture)
		default:
			fmt.Fprint(w, "<html>不是封面</html>")
		}
	}))
	defer server.Close()
	base := t.TempDir()
	dir := filepath.Join(base, "song")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	part := filepath.Join(dir, "audio.part")
	if err := os.WriteFile(part, []byte("音频"), 0600); err != nil {
		t.Fatal(err)
	}
	var m Manager
	send := func(action string, urls ...string) snapshot {
		t.Helper()
		raw, _ := json.Marshal(command{ID: "cover", Task: "song", Directory: base, Action: action, Covers: urls})
		var s snapshot
		if err := json.Unmarshal(m.Dispatch(raw, base), &s); err != nil || s.Decision.Patch != nil || s.Error != "" {
			t.Fatal(err, s)
		}
		return s
	}
	path := filepath.Join(dir, coverFile)
	for _, bad := range []string{"/large", "/chunked", "/short", "/html"} {
		s := send("start", server.URL+bad, server.URL+"/good")
		for !s.Done {
			s = send("poll")
		}
		if data, err := os.ReadFile(path); err != nil || s.Location != coverFile || string(data) != picture {
			t.Fatal(bad, s, err, len(data))
		}
	}
	if s := send("start", "file:///cover.png"); !s.Done || s.Location != "" {
		t.Fatal(s)
	}
	if s := send("start", server.URL+"/slow"); s.Done {
		t.Fatal(s)
	}
	start := time.Now()
	if s := send("cancel"); !s.Done || s.Location != "" || time.Since(start) > 2*time.Second {
		t.Fatal(s)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("取消后残留封面", err)
	}
	if data, err := os.ReadFile(part); err != nil || string(data) != "音频" {
		t.Fatal("封面请求影响音频分片", err)
	}
}
