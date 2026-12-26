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
	"time"

	"github.com/egoist/mygo/audio"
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

// 仍由 MyGo 打开音频文件，但用可控的播放状态和时钟代替系统声卡。
type sessionPlayer struct {
	*audio.Player
	playing  bool
	position time.Duration
}

func (p *sessionPlayer) Play()                   { p.playing = true }
func (p *sessionPlayer) Pause()                  { p.playing = false }
func (p *sessionPlayer) Playing() bool           { return p.playing }
func (p *sessionPlayer) Seek(d time.Duration)    { p.position = d }
func (p *sessionPlayer) Position() time.Duration { return p.position }

func TestWindowsPlaybackRestoresPausedSessionAndSavesChanges(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	t.Setenv("APPDATA", filepath.Join(dir, "appdata"))
	seedPlaybackSongs(t, "a", "b")
	engine := filepath.Join(dir, "Muses")
	if err := os.Mkdir(engine, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(engine, "engine.json"), []byte(`{"port":2345,"token":"test"}`), 0600); err != nil {
		t.Fatal(err)
	}
	trackPath := testWave(t, dir)
	session := playbackSession{
		Original: []string{"a", "b"}, Queue: []string{"b", "a"}, SongID: "a",
		PositionMs: 400, RepeatMode: "one", ShuffleEnabled: true,
	}
	if err := writePlaybackSessionFile(session); err != nil {
		t.Fatal(err)
	}
	var loaded []string
	recorded := func(want ...string) bool {
		stats, err := loadStatistics(t.Context(), "")
		if err != nil || stats.TotalPlayCount != len(want) {
			return false
		}
		for _, id := range want {
			found := false
			for _, v := range stats.TopSongs {
				if v.SongID == id {
					found = true
				}
			}
			if !found {
				return false
			}
		}
		return true
	}
	missing := map[string]bool{}
	sourceErrors := map[string]string{}
	invalidOnlineURL := false
	previous := local
	t.Cleanup(func() { local = previous })
	local = &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		var result any
		switch {
		case req.URL.Path == "/library/queue-track":
			var args map[string]string
			if err := json.NewDecoder(req.Body).Decode(&args); err != nil {
				return nil, err
			}
			result = song{ID: args["songId"], Title: "测试曲目", DurationMs: 4000}
		case req.URL.Path == "/library/playback-source":
			var args map[string]string
			if err := json.NewDecoder(req.Body).Decode(&args); err != nil {
				return nil, err
			}
			id := args["songId"]
			loaded = append(loaded, id)
			if detail := sourceErrors[id]; detail != "" {
				body, err := json.Marshal(map[string]string{"error": detail})
				return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(bytes.NewReader(body))}, err
			}
			if id == "a" && invalidOnlineURL {
				result = map[string]any{
					"sourceType": "ONLINE",
					"location":   map[string]string{"kind": "http", "url": "invalid"},
				}
				break
			}
			path := trackPath
			if missing[id] {
				path = filepath.Join(dir, id+".wav")
			}
			result = map[string]any{
				"song":     song{ID: id, Title: "测试曲目", DurationMs: 4000},
				"location": map[string]string{"kind": "file", "path": path},
			}
		default:
			return nil, fmt.Errorf("收到未预期的请求 %s", req.URL.Path)
		}
		body, err := json.Marshal(result)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body))}, err
	})}
	playback := newPlayback(nil)
	playback.openStream = func(file *os.File) (trackPlayer, error) {
		player, err := audio.OpenStream(file)
		if err != nil {
			return nil, err
		}
		return &sessionPlayer{Player: player}, nil
	}
	playback.outputError = func() error { return nil }
	defer playback.finish()
	var current state
	request := func(action command) {
		t.Helper()
		if err := playback.request(context.Background(), action, &current); err != nil {
			t.Fatal(err)
		}
	}
	request(command{path: "/player/state"})
	if playback.native != nil || len(loaded) != 0 || current.Song == nil || current.DurationMs != 4000 ||
		current.IsPlaying || current.PlaybackError != "" || current.SongID != "a" || current.PositionMs != 400 ||
		!slices.Equal(current.Queue, []string{"b", "a"}) || current.RepeatMode != "one" || !current.ShuffleEnabled {
		t.Fatalf("播放会话恢复不正确：%+v", current)
	}
	request(command{path: "/player/seek", body: map[string]any{"positionMs": int64(750)}})
	savedSession := func() playbackSession {
		t.Helper()
		saved, ok, err := readPlaybackSessionFile()
		if err != nil || !ok {
			t.Fatalf("读取会话文件失败：%v %v", ok, err)
		}
		return saved
	}
	if saved := savedSession(); saved.PositionMs != 750 {
		t.Fatalf("会话未保存新的进度：%+v", saved)
	}
	request(command{path: "/player/seek", body: map[string]any{"positionMs": int64(3001)}})
	request(command{path: "/player/previous"})
	if current.SongID != "a" || current.PositionMs != 0 || current.IsPlaying || len(loaded) != 0 {
		t.Fatalf("超过三秒时按上一首应回到当前歌曲开头并保持暂停：%+v，请求顺序 %v", current, loaded)
	}
	request(command{path: "/player/seek", body: map[string]any{"positionMs": int64(750)}})
	request(command{path: "/player/resume"})
	if !slices.Equal(loaded, []string{"a"}) || !recorded("a") ||
		playback.native == nil || !playback.native.started || current.PositionMs < 750 {
		t.Fatalf("首次播放应解析音源并从调整后的进度继续：%+v，请求顺序 %v", current, loaded)
	}
	request(command{path: "/player/pause"})
	request(command{path: "/player/resume"})
	request(command{path: "/player/pause"})
	if !recorded("a") {
		t.Fatalf("继续同一首歌不应重复登记播放次数")
	}
	request(command{path: "/player/seek", body: map[string]any{"positionMs": int64(3000)}})
	request(command{path: "/player/previous"})
	if current.SongID != "b" || playback.native == nil || !playback.native.started || !slices.Equal(loaded, []string{"a", "b"}) {
		t.Fatalf("暂停在恰好三秒时按上一首应切歌并开始播放：%+v，请求顺序 %v", current, loaded)
	}
	request(command{path: "/player/pause"})
	request(command{path: "/player/next"})
	if current.SongID != "a" || playback.native == nil || !playback.native.started || !slices.Equal(loaded, []string{"a", "b", "a"}) {
		t.Fatalf("暂停时按下一首应切歌并开始播放：%+v，请求顺序 %v", current, loaded)
	}
	missing["b"] = true
	sourceErrors["a"] = "曲目不存在"
	playback.switchTo(context.Background(), "b", true)
	loaded = nil
	request(command{path: "/player/resume"})
	request(command{path: "/player/state"})
	if current.SongID != "a" || current.IsPlaying || current.PlaybackError != "音频文件不存在或已失效，请重新扫描音源。" ||
		!slices.Equal(loaded, []string{"b", "a"}) {
		t.Fatalf("恢复时应尝试下一候选，并在所有候选失败后停止：%+v，请求顺序 %v", current, loaded)
	}
	const onlineFailure = "在线音源解析失败，请检查音源脚本是否可用。"
	sourceErrors["a"] = onlineFailure
	loaded = nil
	request(command{path: "/player/queue-play", body: map[string]any{"songId": "a", "index": 1}})
	request(command{path: "/player/state"})
	if !slices.Equal(loaded, []string{"a", "b"}) || current.IsPlaying {
		t.Fatalf("在线音源解析失败后应尝试下一候选：%+v，请求顺序 %v", current, loaded)
	}
	request(command{path: "/player/queue-play", body: map[string]any{"songId": "b", "index": 0}})
	request(command{path: "/player/state"})
	if current.PlaybackError != onlineFailure {
		t.Fatalf("最后一个候选解析失败时应提示检查在线音源脚本，实际为 %q", current.PlaybackError)
	}
	loaded = nil
	request(command{path: "/player/clear-error", body: map[string]string{"songId": "a"}})
	if current.PlaybackError != "" || len(loaded) != 0 {
		t.Fatalf("关闭播放错误应只清除提示：%+v，请求顺序 %v", current, loaded)
	}
	request(command{path: "/player/retry", body: map[string]string{"songId": "a"}})
	request(command{path: "/player/state"})
	if !slices.Equal(loaded, []string{"a", "b"}) || current.PlaybackError == "" {
		t.Fatalf("重试应从当前曲开始并重新尝试队列：%+v，请求顺序 %v", current, loaded)
	}
	delete(sourceErrors, "a")
	invalidOnlineURL = true
	loaded = nil
	request(command{path: "/player/queue-play", body: map[string]any{"songId": "b", "index": 0}})
	request(command{path: "/player/state"})
	if current.PlaybackError != onlineFailure || !slices.Equal(loaded, []string{"b", "a"}) {
		t.Fatalf("无效在线地址应使用解析失败提示，并在队列候选耗尽后停止：%+v，请求顺序 %v", current, loaded)
	}
	loaded = nil
	request(command{path: "/player/queue-play", body: map[string]any{"songId": "a", "index": 1}})
	request(command{path: "/player/state"})
	if !slices.Equal(loaded, []string{"a", "b"}) {
		t.Fatalf("无效在线地址应继续尝试下一候选，请求顺序 %v", loaded)
	}
	invalidOnlineURL = false
	request(command{path: "/player/repeat", body: map[string]string{"mode": "all"}})
	loaded = nil
	request(command{path: "/player/queue-play", body: map[string]any{"songId": "b", "index": 0}})
	if playback.native == nil || playback.current.SongID != "a" {
		t.Fatalf("首曲失败后应切到剩余曲目：%+v", current)
	}
	playback.native.player.Pause()
	playback.native.heard = true
	playback.native.ended.Store(true)
	request(command{path: "/player/state"})
	request(command{path: "/player/state"})
	if !slices.Equal(loaded, []string{"b", "a"}) || current.IsPlaying || current.SongID != "a" ||
		current.PositionMs != current.DurationMs || current.PlaybackError != "" {
		t.Fatalf("所有候选均已尝试后应停在播完的曲目：%+v，请求顺序 %v", current, loaded)
	}
	request(command{path: "/player/resume"})
	if !slices.Equal(loaded, []string{"b", "a", "a"}) || playback.native == nil || !playback.native.started {
		t.Fatalf("主动恢复应从头重播当前曲：%+v，请求顺序 %v", current, loaded)
	}
	playback.recordPlaybackAttempt("b")
	playback.current.IsPlaying = false
	request(command{path: "/player/resume"})
	if !playback.attemptedSongs["b"] || !current.IsPlaying {
		t.Fatalf("播放中收到继续指令时应保留播放状态及已尝试的曲目：%+v", current)
	}
	request(command{path: "/player/toggle"})
	if current.IsPlaying || !playback.attemptedSongs["b"] {
		t.Fatalf("暂停时应保留已尝试的曲目：%+v", current)
	}
	playback.current.IsPlaying = true
	request(command{path: "/player/resume"})
	if !current.IsPlaying || len(playback.attemptedSongs) != 0 {
		t.Fatalf("主动继续播放时应清空上一轮尝试记录：%+v", current)
	}
	playback.switchTo(context.Background(), "a", true)
	request(command{path: "/player/seek", body: map[string]any{"positionMs": int64(750)}})
	playingTrack := playback.native
	request(command{path: "/player/queue-remove", body: map[string]any{"songId": "a", "index": 1}})
	saved := savedSession()
	if playback.native != playingTrack || current.SongID != "a" || current.PositionMs != 750 ||
		current.currentQueueIndex() != -1 || !slices.Equal(current.Queue, []string{"b"}) ||
		saved.SongID != "" || saved.PositionMs != 0 {
		t.Fatalf("移除当前曲应保留播放器和进度，同时取消队列选中：%+v，已保存会话 %+v", current, saved)
	}
	request(command{path: "/player/queue-clear", body: map[string][]string{"expected": {"b"}}})
	saved = savedSession()
	if len(saved.Queue) != 0 || saved.SongID != "" || saved.PositionMs != 0 {
		t.Fatalf("清空后仍保存了旧曲目：%+v", saved)
	}
	if playback.native != playingTrack || current.SongID != "a" || current.PositionMs != 750 || len(current.Queue) != 0 {
		t.Fatalf("清空队列应保留当前播放器和进度：%+v", current)
	}
	request(command{path: "/player/repeat", body: map[string]string{"mode": "all"}})
	loaded = nil
	playingTrack.ended.Store(true)
	request(command{path: "/player/state"})
	if current.IsPlaying || current.SongID != "a" || len(loaded) != 0 {
		t.Fatalf("空队列在当前曲播完后应停止：%+v，请求顺序 %v", current, loaded)
	}
	request(command{path: "/player/repeat", body: map[string]string{"mode": "one"}})
	request(command{path: "/player/state"})
	if current.IsPlaying || current.SongID != "a" || len(loaded) != 0 {
		t.Fatalf("播放结束后切换到单曲循环应保持停止：%+v，请求顺序 %v", current, loaded)
	}
	request(command{path: "/player/resume"})
	if !slices.Equal(loaded, []string{"a"}) || playback.native == nil || !playback.native.started {
		t.Fatalf("主动继续应重播当前曲：%+v，请求顺序 %v", current, loaded)
	}
	playback.outputError = func() error { return fmt.Errorf("无输出设备") }
	request(command{path: "/player/state"})
	if current.IsPlaying || current.PlaybackError != "无法打开音频输出：无输出设备" {
		t.Fatalf("输出设备不可用时应停止并报告错误：%+v", current)
	}
	loaded = nil
	restored := newPlayback(nil)
	defer restored.close()
	if err := restored.request(context.Background(), command{path: "/player/state"}, &current); err != nil {
		t.Fatal(err)
	}
	if current.SongID != "" || len(current.Queue) != 0 || len(loaded) != 0 {
		t.Fatalf("重启后不应恢复已清空队列中的曲目：%+v，请求顺序 %v", current, loaded)
	}
	for _, status := range []int{401, 403, 429, 404, 502} {
		message, skip := classifyPlaybackFailure(status)
		if message == "" || skip != (status >= 404 && status != 429) {
			t.Fatalf("WebDAV 状态 %d 的跳过策略不正确，实际为 %t（%s）", status, skip, message)
		}
	}
}

func TestPlaybackSourceErrorForMissingWebDAVCredentials(t *testing.T) {
	for _, detail := range []string{"WebDAV 缺少用户名", "WebDAV 缺少密码"} {
		err := &engineHTTPError{status: http.StatusBadRequest, detail: detail}
		if got := playbackSourceError(err); got != "WebDAV 认证失败，请检查账号或重新添加音源。" {
			t.Fatalf("%s 的播放提示为 %q", detail, got)
		}
	}
}

func TestWindowsSkipClearsPlaybackErrorWithEmptyQueue(t *testing.T) {
	for _, path := range []string{"/player/next", "/player/previous"} {
		playback := &windowsPlayback{
			current:        state{SongID: "a", PlaybackError: playbackFileMissing},
			sessionRead:    true,
			skipFailure:    true,
			attemptedSongs: map[string]bool{"a": true},
		}
		var current state
		if err := playback.request(context.Background(), command{path: path}, &current); err != nil {
			t.Fatal(err)
		}
		if current.PlaybackError != "" || current.SongID != "a" || playback.skipFailure || len(playback.attemptedSongs) != 0 {
			t.Fatalf("空队列切歌应清除旧错误并保留当前曲：%+v", current)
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
	if got := nextPlayableAfterFailure(queue, "已移除的歌曲", map[string]bool{"a": true}); got != "b" {
		t.Fatalf("当前曲不在队列时，应从头查找可播放条目，实际为 %q", got)
	}
}

func testWave(t *testing.T, dir string) string {
	t.Helper()
	var wav bytes.Buffer
	wav.WriteString("RIFF")
	const sampleBytes = 64000
	wav.Write(binary.LittleEndian.AppendUint32(nil, sampleBytes+36))
	wav.WriteString("WAVEfmt ")
	for _, value := range []uint32{16, 0x00010001, 8000, 16000, 0x00100002} {
		wav.Write(binary.LittleEndian.AppendUint32(nil, value))
	}
	wav.WriteString("data")
	wav.Write(binary.LittleEndian.AppendUint32(nil, sampleBytes))
	wav.Write(make([]byte, sampleBytes))
	trackPath := filepath.Join(dir, "测试.wav")
	if err := os.WriteFile(trackPath, wav.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return trackPath
}
