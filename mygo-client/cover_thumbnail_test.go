package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func testThumbnailPNG(t *testing.T, red uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 640, 320))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = red
		img.Pix[i+1] = 95
		img.Pix[i+3] = 255
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestCoverFileRefresh(t *testing.T) {
	var cache previewCache
	file := filepath.Join(t.TempDir(), "测试 封面.png")
	var previous uint32
	for i, r := range []uint8{240, 20} {
		if err := os.WriteFile(file, testThumbnailPNG(t, r), 0600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Unix(100000+int64(i), 0)
		if err := os.Chtimes(file, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		got := cache.load(t.Context(), file, nil)
		decoded, err := png.Decode(bytes.NewReader(got.png))
		if err != nil || decoded.Bounds().Dx() != 160 || decoded.Bounds().Dy() != 80 || got.accent == 0 || got.accent == previous {
			t.Fatal(err, got.accent)
		}
		if color.NRGBAModel.Convert(decoded.At(2, 2)).(color.NRGBA).R != r {
			t.Fatal("缩略图未刷新")
		}
		previous = got.accent
	}
	uri := "file://" + (&url.URL{Path: filepath.ToSlash(file)}).EscapedPath()
	if filepath.VolumeName(file) == "" && cache.load(t.Context(), uri, nil).accent != previous {
		t.Fatal("文件地址解码失败")
	}
}

func TestCoverFallbackAndCache(t *testing.T) {
	var cache previewCache
	data := testThumbnailPNG(t, 140)
	decode := func(raw []byte) []byte {
		if len(raw) != 0 {
			t.Fatal("内容 URI 不应传入原图")
		}
		return data
	}
	if got := cache.load(t.Context(), "content://media/1", decode); got.accent == 0 {
		t.Fatal("系统解码失败")
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			w.WriteHeader(404)
			return
		}
		w.Write(data)
	}))
	defer server.Close()
	if cache.load(t.Context(), server.URL, nil).accent != 0 {
		t.Fatal("缓存了失败结果")
	}
	for range 2 {
		if cache.load(t.Context(), server.URL, nil).accent == 0 {
			t.Fatal("网络封面缺失")
		}
	}
	if requests.Load() != 2 {
		t.Fatal(requests.Load())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if cache.load(ctx, server.URL, nil).accent != 0 {
		t.Fatal("已取消请求返回了图片")
	}
	for i := range 21 {
		cache.remember(strconv.Itoa(i), coverPreview{png: data})
	}
	if _, ok := cache.lookup("0"); ok || len(cache.entries) != 20 {
		t.Fatal("缩略图缓存未淘汰旧项")
	}
}

func TestPreviewSystemFallbackAndInputLimit(t *testing.T) {
	var cache previewCache
	file := filepath.Join(t.TempDir(), "other")
	original := []byte("输入格式由系统解码")
	if err := os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	fallback := func(raw []byte) []byte {
		calls++
		if !bytes.Equal(raw, original) {
			t.Fatal("未传递原始数据")
		}
		return testThumbnailPNG(t, 85)
	}
	for range 2 {
		if v := cache.load(t.Context(), file, fallback); v.accent == 0 {
			t.Fatal("系统缩略图未参与取色")
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
	if err := os.Truncate(file, coverInputLimit+1); err != nil {
		t.Fatal(err)
	}
	if v := cache.load(t.Context(), file, fallback); len(v.png) != 0 || calls != 1 {
		t.Fatal("原图超限仍尝试解码")
	}
}
