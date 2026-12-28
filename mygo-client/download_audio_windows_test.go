package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"muses/mygo-client/internal/contract"
)

func downloadAudioFixture(t *testing.T) string {
	t.Helper()
	t.Setenv("APPDATA", t.TempDir())
	folder := filepath.Join(transferDirectory(), "test-audio")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(folder, "audio.part")
}

func TestDownloadInspection(t *testing.T) {
	part := downloadAudioFixture(t)
	header := append(flacHeader(120), 0xFF, 0xF8)
	binary.BigEndian.PutUint64(header[18:], 96000<<44|23<<36|120*96000)
	if err := os.WriteFile(part, header, 0600); err != nil {
		t.Fatal(err)
	}
	data := new(downloadScheduler).reply(t.Context(), []byte(`{"cmd":"inspect","id":"test-audio","name":"audio.part"}`))
	var result struct{ Value contract.DownloadInspection }
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	q := result.Value.Quality
	if q == nil || q.BitDepth != 24 || q.SampleRate != 96000 || !q.Lossless || result.Value.DurationMs == nil || *result.Value.DurationMs != 120000 {
		t.Fatal(string(data))
	}
	for _, names := range [][2]string{{"../test-audio", "audio.part"}, {"test-audio", "../audio.part"}, {"test-audio", part}} {
		if _, err := inspectDownloadFile(t.Context(), names[0], names[1]); err == nil {
			t.Fatal(names)
		}
	}
}

func TestDownloadInspectionSamples(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("缺少 ffmpeg")
	}
	if _, err := decoderTool("ffprobe.exe"); err != nil {
		t.Skip("缺少 ffprobe")
	}
	for _, ext := range []string{"mp3", "flac", "m4a", "wav"} {
		t.Run(ext, func(t *testing.T) {
			part := downloadAudioFixture(t)
			var sample string
			if ext == "mp3" || ext == "flac" {
				sample = makeTaggedSample(t, ffmpeg, ext)
			} else {
				sample = filepath.Join(t.TempDir(), "测试."+ext)
				cmd := exec.CommandContext(t.Context(), ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=1", sample)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatal(err, string(out))
				}
			}
			data, err := os.ReadFile(sample)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(part, data, 0600); err != nil {
				t.Fatal(err)
			}
			got, err := inspectDownloadFile(t.Context(), "test-audio", "audio.part")
			if err != nil || got == nil || got.Quality == nil || got.DurationMs == nil {
				t.Fatal("无法识别下载分片", got, err)
			}
			if *got.DurationMs < 950 || *got.DurationMs > 1100 || got.Quality.Lossless != (ext == "flac" || ext == "wav") || ext == "mp3" && got.Quality.Bitrate < 256 {
				t.Fatal(*got.DurationMs, *got.Quality)
			}
			if files, err := os.ReadDir(filepath.Dir(part)); err != nil || len(files) != 1 {
				t.Fatal(files, err)
			}
		})
	}
}

func TestDownloadBackup(t *testing.T) {
	part := downloadAudioFixture(t)
	data := bytes.Repeat([]byte{9, 8, 7}, 400000)
	write := func(b []byte) {
		t.Helper()
		if err := os.WriteFile(part, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(event string) bool { return manageDownloadBackup(t.Context(), "test-audio", event) }
	write([]byte("候选一"))
	if !run("save") {
		t.Fatal("无法建立备用文件")
	}
	write(data)
	if !run("save") {
		t.Fatal("无法替换备用文件")
	}
	write(nil)
	if run("save") {
		t.Fatal("空分片覆盖了备用文件")
	}
	write([]byte("候选三"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if manageDownloadBackup(ctx, "test-audio", "save") || manageDownloadBackup(t.Context(), "..", "restore") {
		t.Fatal("接受无效请求")
	}
	if !run("restore") {
		t.Fatal("无法恢复备用文件")
	}
	got, err := os.ReadFile(part)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal("恢复内容不一致", err)
	}
	if run("restore") || !run("clear") || !run("save") || !run("clear") {
		t.Fatal("恢复或清理状态错误")
	}
	if files, err := os.ReadDir(filepath.Dir(part)); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}
