package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLocalPlaybackDistinguishesMissingAudioFromAccessFailure(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "test.wav")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if message := localPlaybackFileError(file); message != "" {
		t.Fatalf("存在的普通文件应继续交给解码器，实际提示为 %q", message)
	}
	for _, path := range []string{filepath.Join(dir, "missing.wav"), dir} {
		if message := localPlaybackFileError(path); message != "音频文件不存在或已失效，请重新扫描音源。" {
			t.Fatalf("缺失或不是普通文件的路径应提示重新扫描，实际为 %q", message)
		}
	}
}

func TestWindowsPlaybackRestoresPausedSessionAndSavesChanges(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	engine := filepath.Join(dir, "Muses")
	if err := os.Mkdir(engine, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(engine, "engine.json"), []byte(`{"port":2345,"token":"test"}`), 0600); err != nil {
		t.Fatal(err)
	}
	var wav bytes.Buffer
	wav.WriteString("RIFF")
	wav.Write(binary.LittleEndian.AppendUint32(nil, 16036))
	wav.WriteString("WAVEfmt ")
	for _, value := range []uint32{16, 0x00010001, 8000, 16000, 0x00100002} {
		wav.Write(binary.LittleEndian.AppendUint32(nil, value))
	}
	wav.WriteString("data")
	wav.Write(binary.LittleEndian.AppendUint32(nil, 16000))
	wav.Write(make([]byte, 16000))
	trackPath := filepath.Join(dir, "测试.wav")
	if err := os.WriteFile(trackPath, wav.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	session := playbackSession{
		Original: []string{"a", "b"}, Queue: []string{"b", "a"}, SongID: "a",
		PositionMs: 400, RepeatMode: "one", ShuffleEnabled: true,
	}
	webDavStatus := 0
	previous := local
	t.Cleanup(func() { local = previous })
	local = &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		var result any
		switch {
		case req.URL.Path == "/player/session" && req.Method == http.MethodGet:
			result = session
		case req.URL.Path == "/player/session" && req.Method == http.MethodPost:
			if err := json.NewDecoder(req.Body).Decode(&session); err != nil {
				return nil, err
			}
			result = struct{}{}
		case req.URL.Path == "/library/playback-source":
			result = map[string]any{
				"song":     song{ID: "a", Title: "测试曲目", DurationMs: 1000},
				"location": map[string]string{"kind": "file", "path": trackPath},
			}
		case req.URL.Path == "/library/playback-failure":
			result = map[string]int{"status": webDavStatus}
		default:
			return nil, fmt.Errorf("收到未预期的请求 %s", req.URL.Path)
		}
		body, err := json.Marshal(result)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body))}, err
	})}
	playback := newPlayback(nil)
	defer playback.finish()
	var current state
	request := func(action command) {
		t.Helper()
		if err := playback.request(context.Background(), action, &current); err != nil {
			t.Fatal(err)
		}
	}
	request(command{path: "/player/state"})
	if current.IsPlaying || current.PlaybackError != "" || current.SongID != "a" || current.PositionMs != 400 ||
		!slices.Equal(current.Queue, []string{"b", "a"}) || current.RepeatMode != "one" || !current.ShuffleEnabled {
		t.Fatalf("播放会话恢复不正确：%+v", current)
	}
	request(command{path: "/player/seek", body: map[string]any{"positionMs": int64(750)}})
	if session.PositionMs != 750 {
		t.Fatalf("会话未保存新的进度：%+v", session)
	}
	request(command{path: "/player/queue-clear", body: map[string][]string{"expected": {"b", "a"}}})
	if len(session.Queue) != 0 || session.SongID != "" || session.PositionMs != 0 {
		t.Fatalf("清空后仍保存了旧曲目：%+v", session)
	}
	for _, status := range []int{401, 403, 429, 404, 502} {
		webDavStatus = status
		message, skip := playback.classifyPlaybackFailure(context.Background(), true)
		if message == "" || skip != (status >= 404 && status != 429) {
			t.Fatalf("WebDAV 状态 %d 的跳过策略不正确，实际为 %t（%s）", status, skip, message)
		}
	}
}

func TestNextPlayableAfterFailureWrapsAndStopsAfterAllCandidates(t *testing.T) {
	queue := []string{"a", "b", "c"}
	failed := map[string]bool{"b": true, "c": true}
	if got := nextPlayableAfterFailure(queue, "c", failed); got != "a" {
		t.Fatalf("应从列表末尾回到尚未失败的曲目，实际为 %q", got)
	}
	failed["a"] = true
	if got := nextPlayableAfterFailure(queue, "a", failed); got != "" {
		t.Fatalf("全部候选失败后应停止，实际为 %q", got)
	}
}
