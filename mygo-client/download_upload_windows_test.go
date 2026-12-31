package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"muses/mygo-client/internal/contract"
	"muses/mygo-client/internal/transfer"
)

func TestWindowsUploadQuality(t *testing.T) {
	sample := func(depth, rate uint64) []byte {
		b := append(flacHeader(120), 0xff, 0xf8)
		binary.BigEndian.PutUint64(b[18:], rate<<44|(depth-1)<<36|120*rate)
		return b
	}
	incoming := sample(24, 96000)
	for _, tc := range []struct {
		name                        string
		old                         []byte
		alternate, fallback, upload bool
	}{
		{"没有同名文件", nil, false, false, true},
		{"无损升级", sample(16, 44100), false, false, true},
		{"音质相同", incoming, false, false, false},
		{"采样率下降", sample(16, 192000), false, false, false},
		{"多份旧文件只探测一次本地", sample(16, 44100), true, false, false},
		{"宿主确认同音质时保留远端", incoming, false, true, false},
		{"宿主回传参数后由原生判断升级", sample(16, 44100), false, true, true},
		{"空响应不覆盖", []byte{}, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := filepath.Dir(downloadAudioFixture(t))
			if err := os.WriteFile(filepath.Join(base, "song.flac"), incoming, 0600); err != nil {
				t.Fatal(err)
			}
			var puts, local, probes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "PUT" {
					puts.Add(1)
					b, err := io.ReadAll(r.Body)
					if err != nil || !bytes.Equal(b, incoming) {
						t.Error("上传内容已改变")
					}
					expected := `"v1"`
					if tc.old == nil {
						expected = ""
					}
					if r.Header.Get("If-Match") != expected || tc.old == nil && r.Header.Get("If-None-Match") != "*" {
						t.Error("条件上传标记不正确")
					}
					w.WriteHeader(201)
					return
				}
				old := tc.old
				if tc.alternate && r.URL.Path == "/song.mp3" {
					old = incoming
				} else if r.URL.Path != "/song.flac" || old == nil {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("ETag", `"v1"`)
				switch r.Method {
				case "GET":
					w.Write(old)
				case "HEAD":
					w.WriteHeader(200)
				default:
					t.Errorf("不应修改旧文件 %s", r.Method)
					w.WriteHeader(405)
				}
			}))
			defer server.Close()
			m := transfer.Manager{Inspect: func(ctx context.Context, task, name string) (*contract.DownloadInspection, error) {
				if name == "song.flac" {
					local.Add(1)
				} else {
					probes.Add(1)
					if tc.fallback {
						return nil, nil
					}
				}
				return audioTransfers.Inspect(ctx, task, name)
			}}
			dir := transferDirectory()
			request := map[string]any{"Action": "start", "ID": "quality-test", "Directory": dir, "Task": "test-audio", "URL": server.URL, "Upload": map[string]any{"Name": "song.flac", "ConfirmMS": 3000, "CommitMS": 10000}}
			defer m.Dispatch([]byte(`{"Action":"cancel","ID":"quality-test"}`), dir)
			answered := false
			for range 30 {
				data, _ := json.Marshal(request)
				raw := m.Dispatch(data, dir)
				var reply struct {
					Next, Probe, Error string
					Done, Skipped      bool
				}
				if json.Unmarshal(raw, &reply) != nil || reply.Error != "" {
					t.Fatal(string(raw))
				}
				if reply.Done {
					if reply.Skipped == tc.upload || (puts.Load() == 1) != tc.upload || answered != tc.fallback {
						t.Fatal(string(raw), puts.Load(), answered)
					}
					if tc.old == nil && local.Load() != 0 || tc.old != nil && local.Load() != 1 || tc.alternate && probes.Load() != 2 {
						t.Fatal("探测次数错误", local.Load(), probes.Load())
					}
					if matches, err := filepath.Glob(filepath.Join(base, "quality-*")); err != nil || len(matches) > 0 {
						t.Fatal("遗留探测文件", matches, err)
					}
					return
				}
				request["Action"] = reply.Next
				if reply.Next == "quality" {
					if !tc.fallback || answered || !strings.HasPrefix(reply.Probe, "quality-") {
						t.Fatal(string(raw))
					}
					request["Validator"] = reply.Probe
					for field, name := range map[string]string{"incoming": "song.flac", "existing": reply.Probe} {
						result, err := inspectMobileDownload(t.Context(), "test-audio", name)
						if err != nil || result == nil || result.Quality == nil {
							t.Fatal("移动端探测失败", name, err)
						}
						request[field] = result.Quality
					}
					answered = true
				}
			}
			t.Fatal("上传会话未结束")
		})
	}
}
