package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStableVersionComparison(t *testing.T) {
	for _, sample := range []struct {
		tag, current string
		want         bool
	}{
		{"v0.9.10", "0.9.9-miui", true}, {"v1.0.0", "1.0.0-rc.1+build", true},
		{"v1.0.0", "1.0.0-miui", false}, {"v0.9.9", "0.9.10", false},
		{"v1.0.0-beta", "0.9.10", false}, {"v1x2x3", "0.9.10", false},
	} {
		if got := isNewer(sample.tag, sample.current); got != sample.want {
			t.Fatalf("比较 %s 与 %s 得到 %t", sample.tag, sample.current, got)
		}
	}
}

func TestResumeAndVerify(t *testing.T) {
	payload := []byte("123456")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=3-" {
			http.Error(w, "range", 400)
			return
		}
		w.Header().Set("Content-Range", "bytes 3-5/6")
		w.WriteHeader(206)
		_, _ = w.Write(payload[3:])
	}))
	defer server.Close()
	dir := t.TempDir()
	s, err := New(Config{Directory: dir})
	if err != nil {
		t.Fatal(err)
	}
	part := filepath.Join(dir, "setup.part")
	if err := os.WriteFile(part, payload[:3], 0600); err != nil {
		t.Fatal(err)
	}
	r := release{Size: 6, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(payload))}
	var count int64
	if err := s.transfer(t.Context(), server.URL, part, 6, func(bytes, total, _ int64) { count = bytes }); err != nil {
		t.Fatal(err)
	}
	if count != 6 || !verify(t.Context(), part, r) {
		t.Fatal("续传后的完整文件未通过校验")
	}
	if err := os.WriteFile(part, []byte("654321"), 0600); err != nil {
		t.Fatal(err)
	}
	if verify(t.Context(), part, r) {
		t.Fatal("相同大小的损坏包通过了校验")
	}
}

func TestImportOldDisabledPreference(t *testing.T) {
	dir := t.TempDir()
	key := []byte("auto_update_enabled")
	entry := append([]byte{0x0a, byte(len(key))}, key...)
	entry = append(entry, 0x12, 2, 0x08, 0)
	path := filepath.Join(dir, "legacy.pb")
	if err := os.WriteFile(path, append([]byte{0x0a, byte(len(entry))}, entry...), 0600); err != nil {
		t.Fatal(err)
	}
	config := Config{Directory: dir, LegacySettings: path}
	s, err := New(config)
	if err != nil || s.Info().AutoUpdate {
		t.Fatalf("已关闭的旧设置未迁移：%v", err)
	}
	if _, err := s.SetAuto(true); err != nil {
		t.Fatal(err)
	}
	s, err = New(config)
	if err != nil || !s.Info().AutoUpdate {
		t.Fatalf("重新启动时未读到 Go 设置：%v", err)
	}
}

func TestInstallRevalidatesReadyFile(t *testing.T) {
	s, err := New(Config{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	r := release{Tag: "v1.0.0", Name: "setup.exe", Size: 3, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("abc")))}
	s.ready, s.latest, s.automatic, s.progress = r, r, true, Progress{Phase: "ready"}
	if err := os.WriteFile(s.path(r), bytes.Repeat([]byte{'x'}, 3), 0600); err != nil {
		t.Fatal(err)
	}
	launch := func(string, string) (string, error) { t.Fatal("不应执行损坏的安装包"); return "", nil }
	if _, err := s.Install(context.Background(), "", true, launch); err == nil {
		t.Fatal("损坏安装包应返回错误")
	}
}

type updateTransport func(*http.Request) (*http.Response, error)

func (f updateTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBadMirrorFallsBackToVerifiedOfficialPackage(t *testing.T) {
	t.Setenv("MUSES_UPDATE_MIRRORS", "https://mirror.example/")
	s, err := New(Config{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	payload := "correct"
	r := release{URL: releaseBase + "/download/v1.0.0/setup.exe", Name: "setup.exe", Size: int64(len(payload)),
		Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(payload)))}
	var attempts []string
	s.client = &http.Client{Transport: updateTransport(func(request *http.Request) (*http.Response, error) {
		if request.Header.Get("Range") == "bytes=0-1023" && request.URL.Host == "github.com" {
			return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
		}
		body := payload
		if request.URL.Host == "mirror.example" {
			body = "corrupt"
		}
		if request.Header.Get("Range") == "" {
			attempts = append(attempts, request.URL.Host)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	if err := s.download(t.Context(), r, false, func(int64, int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(attempts, ",") != "mirror.example,github.com" || !verify(t.Context(), s.path(r), r) {
		t.Fatalf("未按预期从坏镜像切换到官方源：%v", attempts)
	}
}

func TestDisabledAutoUpdateDoesNotInstallReadyPackageOnExit(t *testing.T) {
	s, err := New(Config{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	r := release{Tag: "v1.0.0", Name: "setup.exe"}
	s.latest, s.ready, s.automatic, s.progress = r, r, true, Progress{Phase: "ready"}
	if _, err := s.SetAuto(false); err != nil {
		t.Fatal(err)
	}
	result, err := s.Install(t.Context(), "", true, func(string, string) (string, error) {
		t.Fatal("关闭后仍然执行自动安装")
		return "", nil
	})
	if err != nil || result != (Progress{}) {
		t.Fatalf("关闭自动更新后仍尝试处理安装：%+v %v", result, err)
	}
}
