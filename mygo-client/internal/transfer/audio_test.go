package transfer

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func fixture(t *testing.T, handler http.HandlerFunc) (func(string) snapshot, string) {
	t.Helper()
	return resumeFixture(t, handler, "\"song\"")
}
func resumeFixture(t *testing.T, handler http.HandlerFunc, validator string) (func(string) snapshot, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "track"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "track", "audio.part")
	if err := os.WriteFile(path, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	var manager Manager
	return func(action string) snapshot {
		data, _ := json.Marshal(command{Action: action, ID: "s", Task: "track", Directory: dir, URL: server.URL, Validator: validator})
		var state snapshot
		if err := json.Unmarshal(manager.Dispatch(data, dir), &state); err != nil {
			t.Fatal(err)
		}
		return state
	}, path
}

func finish(t *testing.T, call func(string) snapshot) snapshot {
	t.Helper()
	state := call("start")
	for i := 0; i < 20 && !state.Done; i++ {
		state = call("poll")
	}
	if !state.Done {
		call("cancel")
		t.Fatal("下载未结束")
	}
	return state
}

func TestResumeAndRestart(t *testing.T) {
	for _, status := range []int{200, 206, 416} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var count atomic.Int32
			call, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.UserAgent() != "lx-music" || r.Header.Get("Accept-Encoding") != "identity" {
					t.Error("请求头错误")
				}
				if count.Add(1) == 1 {
					if r.Header.Get("Range") != "bytes=3-" || r.Header.Get("If-Range") != "\"song\"" {
						t.Error("续传头错误")
					}
					if status == 416 {
						w.WriteHeader(416)
						return
					}
					if status == 206 {
						w.Header().Set("Content-Range", "bytes 3-5/6")
						w.WriteHeader(206)
						io.WriteString(w, "def")
						return
					}
				} else if r.Header.Get("Range") != "" {
					t.Error("未重置续传位置")
				}
				w.Header().Set("ETag", "W/\"weak\"")
				w.Header().Set("Last-Modified", "date")
				io.WriteString(w, "abcdef")
			})
			s := finish(t, call)
			b, err := os.ReadFile(path)
			if err != nil || string(b) != "abcdef" || s.Error != "" || s.Bytes != 6 || s.Total == nil || *s.Total != 6 {
				t.Fatal(s, string(b), err)
			}
			if status != 206 && s.Validator != "date" {
				t.Fatal(s)
			}
		})
	}
}

func TestRejectInvalidResponse(t *testing.T) {
	for _, status := range []int{206, 403, 404, 410, 500} {
		call, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "bytes 0-2/6")
			w.WriteHeader(status)
			io.WriteString(w, "xyz")
		})
		s := finish(t, call)
		b, _ := os.ReadFile(path)
		if s.Error == "" || string(b) != "abc" || s.Unavailable != (status >= 400 && status < 500) {
			t.Fatal(status, s, string(b))
		}
	}
}

func TestCancelClosesResponse(t *testing.T) {
	stopped := make(chan struct{})
	call, _ := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "started")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(stopped)
	})
	state := call("start")
	for i := 0; i < 10 && !state.Ready; i++ {
		state = call("poll")
	}
	if s := call("cancel"); !s.Done || s.Error == "" {
		t.Fatal(s)
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("取消后连接仍在读取")
	}
	if s := call("poll"); s.Ready || s.Error == "" {
		t.Fatal(s)
	}
}

func TestRejectOutsideDirectory(t *testing.T) {
	dir := t.TempDir()
	var m Manager
	for _, task := range []string{"..", "../other", "a/b", "a\\b", ""} {
		if j := m.open(command{ID: "s", Action: "start", Directory: dir, Task: task}, dir); j != nil {
			t.Fatal(task)
		}
	}
}

func TestAudioExtension(t *testing.T) {
	for header, want := range map[string]string{"fLaC": "flac", "ID3": "mp3", "OggS": "ogg", "RIFF": "", "RIFF1234WAVE": "wav", "1234ftyp": "m4a", "\xff\xf1": "aac", "\xff\xfb": "mp3", "<html>": ""} {
		if got := extension([]byte(header)); got != want {
			t.Errorf("%q: %q", header, got)
		}
	}
	call, _ := fixture(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "RIFF1234WAVE") })
	if s := finish(t, call); s.Extension != "wav" {
		t.Fatal(s)
	}
}

func TestChangedValidatorRestartsOnce(t *testing.T) {
	for _, tc := range []struct {
		name, key, old, next string
		fail                 bool
	}{
		{"实体标记", "ETag", "\"old\"", "\"new\"", false},
		{"修改日期", "Last-Modified", "Wed, 21 Oct 2015 07:28:00 GMT", "Thu, 22 Oct 2015 07:28:00 GMT", false},
		{"完整请求失败", "ETag", "\"old\"", "\"new\"", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			call, path := resumeFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(tc.key, tc.next)
				if requests.Add(1) == 1 {
					if r.Header.Get("If-Range") != tc.old || r.Header.Get("Range") != "bytes=3-" {
						t.Error("未请求续传")
					}
					w.Header().Set("Content-Range", "bytes 3-5/6")
					w.WriteHeader(206)
					io.WriteString(w, "XYZ")
					return
				}
				if r.Header.Get("Range") != "" || r.Header.Get("If-Range") != "" {
					t.Error("未取消续传")
				}
				if tc.fail {
					w.WriteHeader(503)
					return
				}
				io.WriteString(w, "NEWXYZ")
			}, tc.old)
			state := finish(t, call)
			data, err := os.ReadFile(path)
			if err != nil || requests.Load() != 2 {
				t.Fatal(err, requests.Load())
			}
			if tc.fail {
				if string(data) != "abc" || state.Decision.Error == nil || state.Decision.Done {
					t.Fatal(string(data), state)
				}
			} else if string(data) != "NEWXYZ" || !state.Decision.Done || state.Decision.Patch == nil || state.Validator != tc.next {
				t.Fatal(string(data), state)
			}
		})
	}
}

func TestResumeRejectsExcessBytes(t *testing.T) {
	call, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", "bytes 3-5/6")
		w.WriteHeader(206)
		w.(http.Flusher).Flush()
		io.WriteString(w, "defg")
	})
	state := finish(t, call)
	data, err := os.ReadFile(path)
	if err != nil || state.Decision.Error == nil || len(data) > 6 {
		t.Fatal(string(data), err, state)
	}
}
