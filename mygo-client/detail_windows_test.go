package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCoverBytes(t *testing.T) {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 8, 5))); err != nil {
		t.Fatal(err)
	}
	e, err := handshake([]byte(`{"port":47821,"token":""}`))
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data.Bytes()))}, nil
	})}
	var raw []byte
	if err := e.request(context.Background(), client, mediaPath("/cover", "a"), nil, &raw); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, data.Bytes()) {
		t.Fatal("封面字节不匹配")
	}
}

func TestStartupUpdateDismissDuringDownloadKeepsOffer(t *testing.T) {
	base := t.TempDir()
	t.Setenv("LOCALAPPDATA", base)
	dir := filepath.Join(base, "Muses")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "engine.json"), []byte(`{"port":2345,"token":"test"}`), 0600); err != nil {
		t.Fatal(err)
	}
	old := local
	defer func() { local = old }()
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"tag":"v9.9.9","phase":"downloading"}`))}, nil
	})}
	update := ui.NewSignal(&appUpdateInfo{Tag: "v9.9.9"})
	tt := ui.NewTester(func() { startupUpdateDialog(update) }, 500, 500)
	defer tt.Close()
	if err := tt.Click("立即更新"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "正在下载更新")
	tt.Key(0, ui.KeyEscape)
	waitText(t, tt, "发现新版本 v9.9.9")
	tt.Key(0, ui.KeyEscape)
	if update.Peek() != nil {
		t.Fatal("退出版本提示后应关闭弹窗")
	}
}

func TestDetailRoundTrip(t *testing.T) {
	base := t.TempDir()
	t.Setenv("LOCALAPPDATA", base)
	dir := filepath.Join(base, "Muses")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "engine.json"), []byte(`{"port":2345,"token":"test"}`), 0600); err != nil {
		t.Fatal(err)
	}
	const id = "歌 +&/1"
	old := local
	defer func() { local = old }()
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/settings/playback" && r.Method == "GET" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
		}
		if r.Method != "GET" || r.Host != "127.0.0.1:2345" || r.Header.Get("Authorization") != "Bearer test" || r.URL.Query().Get("songId") != id || len(r.URL.Query()) != 1 {
			return nil, fmt.Errorf("曲目请求不匹配")
		}
		status, raw := 200, `{"text":"[00:01]第一句","format":"lrc"}`
		switch r.URL.Path {
		case "/cover":
			status, raw = 404, "no cover"
		case "/lyrics":
		default:
			return nil, fmt.Errorf("未知路径")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})}
	songA := song{ID: id, Title: "春雨", Artist: "歌手", Album: "专辑"}
	v := screen{player: ui.NewSignalFunc(state{SongID: id, Song: &songA, PositionMs: 1000, DurationMs: 80000}, nil), songs: ui.NewSignal(&library{Songs: []song{songA, {ID: "b", Title: "冬雪"}}}), busy: ui.NewSignal(false), libraryError: ui.NewSignal(""), playerError: ui.NewSignal(""), commandError: ui.NewSignal("")}
	v.preferences = ui.NewSignalFunc(playbackSettings{Translation: true, Romanization: true, CoverContentColor: true}, nil)
	v.settingsBusy = ui.NewSignal(false)
	v.settingsError = ui.NewSignal("")
	v.startupUpdate = ui.NewSignal[*appUpdateInfo](nil)
	v.songMenu = ui.NewSignal[*songActions](nil)
	v.favoritesRevision = ui.NewSignal(0)
	v.trackCommandPending = ui.NewSignal(false)
	v.nativeOpening = ui.NewSignal(false)
	v.sourceRemoval = ui.NewSignal("")
	v.queueAdded = make(map[string]song)
	v.viewContext = context.Background()
	tt := ui.NewTester(v.content, 320, 540)
	defer tt.Close()
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatalf("%v %q", err, tt.Texts())
		}
		for range 20 {
			tt.Frame()
		}
	}
	click("播放详情")
	waitText(t, tt, "无封面")
	tt.Drag(ui.Point{X: 280, Y: 300}, ui.Point{X: 40, Y: 300})
	for range 20 {
		tt.Frame()
	}
	waitText(t, tt, "第一句")
	for _, s := range []string{"春雨", "歌手"} {
		if _, ok := tt.Find(s); !ok {
			t.Errorf("窄屏缺失 %q %q", s, tt.Texts())
		}
	}
	for _, s := range []string{"返回曲库", "封面", "歌词", "专辑"} {
		if _, ok := tt.Find(s); ok {
			t.Errorf("窄屏不应出现 %q %q", s, tt.Texts())
		}
	}
	tt.Drag(ui.Point{X: 40, Y: 300}, ui.Point{X: 280, Y: 300})
	for range 20 {
		tt.Frame()
	}
	for _, s := range []string{"上一首", "继续", "下一首"} {
		if _, ok := tt.Find(s); !ok {
			t.Errorf("封面面板缺失 %q %q", s, tt.Texts())
		}
	}
	tt.Key(ui.Modifiers(0), ui.KeyBack)
	for range 20 {
		tt.Frame()
	}
	waitText(t, tt, "首页")
	if _, open := tt.Find("无封面"); open {
		t.Fatal("返回键应收起播放页")
	}
	click("播放详情")
	waitText(t, tt, "无封面")
	tt.Drag(ui.Point{X: 160, Y: 90}, ui.Point{X: 160, Y: 260})
	for range 30 {
		tt.Frame()
	}
	if _, open := tt.Find("无封面"); open {
		t.Fatal("向下拖过阈值应收起播放页")
	}
	click("播放详情")
	waitText(t, tt, "无封面")
	tt.FingerDown(ui.Point{X: 160, Y: 90})
	tt.FingerMove(ui.Point{X: 160, Y: 130})
	tt.FingerUp(ui.Point{X: 160, Y: 130})
	for range 30 {
		tt.Frame()
	}
	if _, open := tt.Find("无封面"); !open {
		t.Fatal("向下拖未过阈值应保留播放页")
	}
	tt.FingerDown(ui.Point{X: 160, Y: 90})
	tt.FingerMove(ui.Point{X: 160, Y: 160})
	tt.FingerMove(ui.Point{X: 160, Y: 265})
	tt.FingerUp(ui.Point{X: 160, Y: 265})
	for range 30 {
		tt.Frame()
	}
	if _, open := tt.Find("无封面"); open {
		t.Fatal("触屏下滑过阈值应收起播放页")
	}
	click("我的")
	const safeBottom = 32
	tt.SetInsets(0, 0, safeBottom, 0)
	tt.Scroll(ui.Point{X: 160, Y: 245}, 0, 1200)
	tt.Advance(350 * time.Millisecond)
	settings, found := tt.Find("设置")
	if !found || settings.Y+settings.H > 540-dockScrollSpace-safeBottom+8 {
		t.Fatalf("滚到底时应在悬浮导航上方露出最后一个入口，实际为 %+v", settings)
	}
	click("设置")
	waitText(t, tt, "播放控件歌词")
}
