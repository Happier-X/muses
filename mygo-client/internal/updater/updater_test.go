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

func TestFetchFallsBackToReleasePageAndChecksumFile(t *testing.T) {
	digest := strings.Repeat("a", 64)
	s, err := New(Config{Version: "0.9.10", Directory: t.TempDir(),
		AssetName: func(tag string) string { return "Muses-" + tag + "-setup.exe" }})
	if err != nil {
		t.Fatal(err)
	}
	s.client = &http.Client{Transport: updateTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case releaseAPI:
			return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader("rate limited"))}, nil
		case releaseBase + "/latest":
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{releaseBase + "/tag/v0.9.11"}}, Body: http.NoBody}, nil
		case releaseBase + "/download/v0.9.11/SHA256SUMS":
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(digest + "  Muses-v0.9.11-setup.exe\n"))}, nil
		default:
			t.Fatalf("意外请求 %s", req.URL)
			return nil, nil
		}
	})}
	info, err := s.Check(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	if info.Tag != "v0.9.11" || info.AssetName != "Muses-v0.9.11-setup.exe" || info.Unverified ||
		info.SizeBytes != 0 || !strings.HasSuffix(info.ReleasePage, "/tag/v0.9.11") {
		t.Fatalf("回退更新信息不正确：%+v", info)
	}
}

func TestFetchFallbackRequiresChecksumForNewerRelease(t *testing.T) {
	s, err := New(Config{Version: "0.9.10", Directory: t.TempDir(),
		AssetName: func(tag string) string { return "Muses-" + tag + "-setup.exe" }})
	if err != nil {
		t.Fatal(err)
	}
	s.client = &http.Client{Transport: updateTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case releaseAPI:
			return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader("rate limited"))}, nil
		case releaseBase + "/latest":
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{releaseBase + "/tag/v0.9.11"}}, Body: http.NoBody}, nil
		case releaseBase + "/download/v0.9.11/SHA256SUMS":
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("not found"))}, nil
		default:
			t.Fatalf("意外请求 %s", req.URL)
			return nil, nil
		}
	})}
	if _, err := s.Check(t.Context(), false); err == nil {
		t.Fatal("缺少校验文件时不应返回可更新版本")
	}
}

func TestFetchFallbackSkipsWhenAlreadyLatest(t *testing.T) {
	s, err := New(Config{Version: "0.9.11", Directory: t.TempDir(),
		AssetName: func(tag string) string { return "Muses-" + tag + "-setup.exe" }})
	if err != nil {
		t.Fatal(err)
	}
	s.client = &http.Client{Transport: updateTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case releaseAPI:
			return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader("rate limited"))}, nil
		case releaseBase + "/latest":
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{releaseBase + "/tag/v0.9.11"}}, Body: http.NoBody}, nil
		default:
			t.Fatalf("意外请求 %s", req.URL)
			return nil, nil
		}
	})}
	info, err := s.Check(t.Context(), false)
	if err != nil || info.Tag != "" {
		t.Fatalf("已是最新时不应回退下载：%+v %v", info, err)
	}
}

func TestChannelAssets(t *testing.T) {
	const tag = "v1.0.0"
	var assets []string
	for _, name := range []string{
		"Muses-v1.0.0-setup.exe", "muses-v1.0.0-mi.apk", "muses-v1.0.0.apk",
		"muses-v1.0.0-arm64-v8a.apk", "muses-v1.0.0-mi-armeabi-v7a.apk", "muses-v1.0.0-x86_64.apk",
	} {
		assets = append(assets, fmt.Sprintf(`{"name":%q,"browser_download_url":%q,"size":1024,"digest":"sha256:%s"}`, name, releaseBase+"/download/"+tag+"/"+name, strings.Repeat("a", 64)))
	}
	body := fmt.Sprintf(`{"tag_name":%q,"assets":[%s]}`, tag, strings.Join(assets, ","))
	for _, tc := range []struct {
		asset func(string) string
		want  string
	}{
		{AndroidAssetName("com.muses.player", "unknown"), "muses-v1.0.0.apk"},
		{AndroidAssetName("com.miui.player", "unknown"), "muses-v1.0.0-mi.apk"},
		{AndroidAssetName("com.muses.player", "arm64"), "muses-v1.0.0-arm64-v8a.apk"},
		{AndroidAssetName("com.miui.player", "arm"), "muses-v1.0.0-mi-armeabi-v7a.apk"},
		{AndroidAssetName("com.muses.player", "amd64"), "muses-v1.0.0-x86_64.apk"},
	} {
		s, err := New(Config{Version: "0.9.0", Directory: t.TempDir(), AssetName: tc.asset})
		if err != nil {
			t.Fatal(err)
		}
		fetch := func(raw string) (release, error) {
			s.client = &http.Client{Transport: updateTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
			})}
			return s.fetchOnce(t.Context())
		}
		result, err := fetch(body)
		if err != nil || result.Name != tc.want || !result.verified() || result.Size != 1024 {
			t.Fatal(result, err)
		}
		for _, bad := range []string{"{", "{}", `{"tag_name":"v1.0.0","assets":[]}`, strings.ReplaceAll(body, releaseBase, "https://invalid.example"), strings.ReplaceAll(body, "tag_name", "missing")} {
			if r, _ := fetch(bad); r.URL != "" || r.Name != "" {
				t.Fatal("错误选中安装包", r)
			}
		}
	}
}
