package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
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

func BenchmarkCoverPreview(b *testing.B) {
	for _, size := range []int{160, 1024} {
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			img := image.NewNRGBA(image.Rect(0, 0, size, size))
			rng := rand.New(rand.NewPCG(1, 2))
			for i := range img.Pix {
				img.Pix[i] = byte(rng.Uint32())
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				b.Fatal(err)
			}
			uri := "content://media/1"
			decode := func([]byte) []byte { return buf.Bytes() }
			if size > 160 {
				uri = filepath.Join(b.TempDir(), "封面.png")
				if err := os.WriteFile(uri, buf.Bytes(), 0600); err != nil {
					b.Fatal(err)
				}
				decode = nil
			}
			for b.Loop() {
				var cache previewCache
				if len(cache.load(b.Context(), uri, decode).png) == 0 {
					b.Fatal("封面加载失败")
				}
			}
		})
	}
}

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

func TestPreviewCacheByteLimit(t *testing.T) {
	var cache previewCache
	put := func(key string, capacity int) {
		cache.remember(key, coverPreview{png: make([]byte, 1, capacity)})
	}
	const quarter = previewCacheLimit / 4
	put("a", quarter)
	put("b", quarter)
	put("c", quarter)
	put("a", 2*quarter)
	if cache.bytes != previewCacheLimit || len(cache.entries) != 3 {
		t.Fatal("重复写入未扣除旧缓冲区")
	}
	cache.lookup("b")
	put("d", 3*quarter)
	put("e", previewCacheLimit+1)
	if cache.bytes != previewCacheLimit || len(cache.entries) != 2 || cache.entries["b"].png == nil || cache.entries["d"].png == nil {
		t.Fatal("未按最近使用顺序淘汰，或超限图片挤占了缓存")
	}
	cache.clear()
	put("new", quarter)
	if cache.bytes != quarter || len(cache.entries) != 1 || len(cache.recent) != 1 {
		t.Fatal("内存告警后缩略图缓存未重置")
	}
}

func TestSystemPreviewPNG(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 160, 80))
	img.SetNRGBA(0, 0, color.NRGBA{R: 200, A: 128})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	v := decodePreview(data, true)
	if len(v.png) == 0 || &v.png[0] != &data[0] || v.accent != decodePreview(data, false).accent {
		t.Fatal("系统缩略图应保留原始透明像素和取色结果")
	}
	if len(decodePreview(data[:len(data)/2], true).png) != 0 {
		t.Fatal("未拒绝损坏的系统缩略图")
	}
	large := decodePreview(testThumbnailPNG(t, 90), true)
	cfg, err := png.DecodeConfig(bytes.NewReader(large.png))
	if err != nil || cfg.Width != 160 || cfg.Height != 80 {
		t.Fatal("系统返回大图时仍需缩小", err)
	}
}

func TestCoverInputLengths(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/short":
			w.Header().Set("Content-Length", "4")
		case "/chunked":
			w.(http.Flusher).Flush()
		}
		w.Write([]byte("abc"))
	}))
	defer server.Close()
	for _, path := range []string{"/fixed", "/chunked"} {
		if string(readCoverInput(t.Context(), server.URL+path)) != "abc" {
			t.Fatal("读取封面失败", path)
		}
	}
	if readCoverInput(t.Context(), server.URL+"/short") != nil {
		t.Fatal("未拒绝传输中断的封面")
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
