package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"muses/mygo-client/internal/contract"
)

func taggedAudioFrames(t *testing.T, b []byte, ext string) []byte {
	t.Helper()
	if ext == "mp3" {
		if len(b) < 10 || string(b[:3]) != "ID3" {
			t.Fatal("缺少 ID3 头")
		}
		n := id3Size(b[6:10])
		if n < 0 || n+10 >= len(b) {
			t.Fatal(n)
		}
		return b[10+n:]
	}
	if len(b) < 4 || string(b[:4]) != "fLaC" {
		t.Fatal("缺少 FLAC 头")
	}
	b = b[4:]
	for len(b) >= 4 {
		last := b[0]&128 != 0
		n := int(binary.BigEndian.Uint32(b) & 0xffffff)
		if n+4 >= len(b) {
			t.Fatal(n)
		}
		b = b[n+4:]
		if last {
			return b
		}
	}
	t.Fatal("缺少音频帧")
	return nil
}

func TestDownloadTagsSamples(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("缺少 ffmpeg")
	}
	if _, err := decoderTool("ffprobe.exe"); err != nil {
		t.Skip("缺少 ffprobe")
	}
	for _, ext := range []string{"mp3", "flac"} {
		t.Run(ext, func(t *testing.T) {
			part := downloadAudioFixture(t)
			original, err := os.ReadFile(makeTaggedSample(t, ffmpeg, ext))
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(part, original, 0600); err != nil {
				t.Fatal(err)
			}
			var cover bytes.Buffer
			if err = png.Encode(&cover, image.NewRGBA(image.Rect(0, 0, 7, 11))); err != nil {
				t.Fatal(err)
			}
			req := downloadTagRequest{Cmd: "embed", ID: "test-audio", Name: "成品." + ext, Changes: contract.ScrapeChanges{Title: new("测试标题"), Artist: new("甲 / 乙"), Album: new("新专辑"), Lyrics: new("[00:00.00]测试文本")}, Art: cover.Bytes()}
			data, _ := json.Marshal(req)
			var answer struct{ Value *string }
			reply := downloadTagsReply(t.Context(), data)
			if json.Unmarshal(reply, &answer) != nil || answer.Value == nil {
				t.Fatal(string(reply))
			}
			path := filepath.Join(filepath.Dir(part), req.Name)
			tagged, err := os.ReadFile(path)
			if err != nil || fmt.Sprintf("%x", sha256.Sum256(tagged)) != *answer.Value {
				t.Fatal("校验值不一致", err)
			}
			if !bytes.Equal(taggedAudioFrames(t, original, ext), taggedAudioFrames(t, tagged, ext)) {
				t.Fatal("音频帧发生变化")
			}
			if raw, err := os.ReadFile(part); err != nil || !bytes.Equal(raw, original) {
				t.Fatal("原始分片被修改", err)
			}
			tags, ok := probePlaybackTags(t.Context(), path)
			if !ok || tags.Title != *req.Changes.Title || tags.Artist != *req.Changes.Artist || tags.Album != *req.Changes.Album || tags.Lyrics != *req.Changes.Lyrics || !bytes.Equal(tags.Cover, req.Art) {
				t.Fatalf("回读失败 %t %q %q %q %q 封面长度 %d", ok, tags.Title, tags.Artist, tags.Album, tags.Lyrics, len(tags.Cover))
			}
			if err = os.WriteFile(part, tagged, 0600); err != nil {
				t.Fatal(err)
			}
			req.Changes = contract.ScrapeChanges{Title: new("修改标题"), Lyrics: new("")}
			req.Art = nil
			if writeDownloadTags(t.Context(), &req) == "" {
				t.Fatal("再次写入失败")
			}
			tags, ok = probePlaybackTags(t.Context(), path)
			if !ok || tags.Title != "修改标题" || tags.Artist != "甲 / 乙" || tags.Lyrics != "" || !bytes.Equal(tags.Cover, cover.Bytes()) {
				t.Fatal("更新未保留其他字段", tags.Title, tags.Artist, tags.Lyrics)
			}
		})
	}
}

func TestTagPaddingReadOnly(t *testing.T) {
	frame := make([]byte, 128)
	copy(frame, "\xff\xfb\x90\x00")
	copy(frame[36:], "Xing\x00\x00\x00\x01\x00\x00\x00\x01")
	for name, data := range map[string][]byte{
		"填充.mp3":   append([]byte("ID3\x04\x00\x00\x00\x00\x00\x02\x00x"), frame...),
		"尾字节.flac": append(flacHeader(3), 0x84, 0, 0, 9, 0, 0, 0, 0, 0, 0, 0, 0, 'x', 0xff, 0xf8),
	} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if !readLocalHeader(scanTarget{}, &scannedFile{Path: path}) {
			t.Fatal(name, "扫描应容忍标签尾部的未知字节")
		}
		if audioTagHeader(bufio.NewReader(bytes.NewReader(data)), name, contract.TagPlan{}, nil) != nil {
			t.Fatal(name, "写回不能丢弃未知字节")
		}
	}
}

func TestDownloadTagsGuard(t *testing.T) {
	part := downloadAudioFixture(t)
	dir := filepath.Dir(part)
	req := downloadTagRequest{Cmd: "embed", ID: "test-audio", Name: "成品.mp3", Changes: contract.ScrapeChanges{Title: new("测试")}}
	file := filepath.Join(dir, req.Name)
	if err := os.WriteFile(file, []byte("原缓存"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, b := range [][]byte{[]byte("ID3"), []byte("ID3\x03\x00\x00\x7f\x7f\x7f\x7f"), []byte("ID3\x04\x00\x80\x00\x00\x00\x00")} {
		if err := os.WriteFile(part, b, 0600); err != nil {
			t.Fatal(err)
		}
		if writeDownloadTags(t.Context(), &req) != "" {
			t.Fatal("未回退特殊或损坏的文件")
		}
	}
	frames := bytes.Repeat([]byte{255, 251, 144, 0, 0}, 120001)
	if err := os.WriteFile(part, frames, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if writeDownloadTags(ctx, &req) != "" {
		t.Fatal("取消仍写入")
	}
	req.Art = []byte("<html>")
	if writeDownloadTags(t.Context(), &req) != "" {
		t.Fatal("接受了错误封面")
	}
	req.Art = nil
	req.Name = "../外部.mp3"
	if writeDownloadTags(t.Context(), &req) != "" {
		t.Fatal("接受了外部路径")
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "原缓存" {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	req.Name = filepath.Base(file)
	digest := writeDownloadTags(t.Context(), &req)
	got, err := os.ReadFile(file)
	if err != nil || digest != fmt.Sprintf("%x", sha256.Sum256(got)) || !bytes.Equal(taggedAudioFrames(t, got, "mp3"), frames) {
		t.Fatal("跨块写入后校验值或音频帧不一致", err)
	}
}

// 让带中文歌词的旧版 ID3 和超过普通回调上限的封面走实际桌面接口。
func TestDownloadTagsLargeCover(t *testing.T) {
	part := downloadAudioFixture(t)
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("缺少 ffmpeg")
	}
	if _, err := decoderTool("ffprobe.exe"); err != nil {
		t.Skip("缺少 ffprobe")
	}
	sample, err := os.ReadFile(makeTaggedSample(t, ffmpeg, "mp3"))
	if err != nil {
		t.Fatal(err)
	}
	frames := taggedAudioFrames(t, sample, "mp3")
	old := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x0dTCON\x00\x00\x00\x03\x00\x00\x00AB"), frames...)
	if err = os.WriteFile(part, old, 0600); err != nil {
		t.Fatal(err)
	}
	var cover bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	if err = encoder.Encode(&cover, image.NewRGBA(image.Rect(0, 0, 640, 480))); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"op": "downloadTags", "cmd": "embed", "id": "test-audio", "name": "中文.mp3", "changes": map[string]string{"title": "中文标题", "lyrics": "第一行\n第二行"}, "art": cover.Bytes()})
	if err != nil || len(raw) <= 1<<20 {
		t.Fatal(len(raw), err)
	}
	r := httptest.NewRequest("POST", contract.CatalogPath, bytes.NewReader(raw))
	r.Header.Set("Authorization", "Bearer test")
	w := httptest.NewRecorder()
	catalogHandler("test", nil).ServeHTTP(w, r)
	var reply struct{ Value string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil || len(reply.Value) != 64 {
		t.Fatal(w.Code, w.Body.String())
	}
	path := filepath.Join(filepath.Dir(part), "中文.mp3")
	b, err := os.ReadFile(path)
	if err != nil || len(b) < 10 || b[3] != 3 || !bytes.Contains(b, old[10:23]) || !bytes.Equal(taggedAudioFrames(t, b, "mp3"), frames) {
		t.Fatal("原版本、流派或音频帧改变", err)
	}
	tags, ok := probePlaybackTags(t.Context(), path)
	if !ok || tags.Title != "中文标题" || tags.Lyrics != "第一行\n第二行" || !bytes.Equal(tags.Cover, cover.Bytes()) {
		t.Fatalf("回读失败 %q %q %d", tags.Title, tags.Lyrics, len(tags.Cover))
	}
}

func TestDownloadRemoteCover(t *testing.T) {
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Write(imageData.Bytes())
		case "/large":
			w.Header().Set("Content-Length", fmt.Sprint(coverInputLimit+1))
		case "/html":
			w.Write([]byte("<html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	part := downloadAudioFixture(t)
	frames := append([]byte{255, 251, 144, 0}, make([]byte, 1024)...)
	if err := os.WriteFile(part, frames, 0600); err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct {
		urls  []string
		cover bool
	}{
		{[]string{srv.URL + "/html", srv.URL + "/ok"}, true},
		{[]string{srv.URL + "/large", srv.URL + "/missing"}, false},
		{[]string{"file://" + part}, false},
		{nil, false},
	} {
		name := fmt.Sprintf("样本%d.mp3", i)
		data, _ := json.Marshal(map[string]any{"cmd": "remote", "id": "test-audio", "name": name, "urls": tc.urls, "changes": map[string]string{"lyrics": "测试文本"}})
		var reply struct{ Value *contract.DownloadEmbedResult }
		raw := downloadTagsReply(t.Context(), data)
		if json.Unmarshal(raw, &reply) != nil || reply.Value == nil || reply.Value.Cover != tc.cover {
			t.Fatalf("%d: %s", i, raw)
		}
		b, err := os.ReadFile(filepath.Join(filepath.Dir(part), name))
		if err != nil || !bytes.HasSuffix(b, frames) || !bytes.Contains(b, []byte("测试文本")) || bytes.Contains(b, imageData.Bytes()) != tc.cover || reply.Value.Hash != fmt.Sprintf("%x", sha256.Sum256(b)) {
			t.Fatalf("第%d组文件回读失败 %v", i, err)
		}
	}
}
