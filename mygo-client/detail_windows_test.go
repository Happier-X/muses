package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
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
	if err := e.request(context.Background(), client, "/binary", nil, &raw); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, data.Bytes()) {
		t.Fatal("封面字节不匹配")
	}
}

func TestStartupUpdateDismissDuringDownloadKeepsOffer(t *testing.T) {
	update := ui.NewSignal(&appUpdateInfo{Tag: "v9.9.9"})
	download := func(_ context.Context, action, tag string) (updateDownloadProgress, error) {
		return updateDownloadProgress{Tag: tag, Phase: "downloading"}, nil
	}
	tt := ui.NewTester(func() { startupUpdateDialogWithDownload(update, download) }, 500, 500)
	defer checkAndCloseUI(t, tt)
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

func newDetailTestScreen(t *testing.T) *screen {
	base := t.TempDir()
	t.Setenv("LOCALAPPDATA", base)
	t.Setenv("APPDATA", base)
	dir := filepath.Join(base, "Muses")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "engine.json"), []byte(`{"port":2345,"token":"test"}`), 0600); err != nil {
		t.Fatal(err)
	}
	const id = "online:歌 +&/1"
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/settings/playback" && r.Method == "GET" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
		}
		if r.Method != "GET" || r.Host != "127.0.0.1:2345" || r.Header.Get("Authorization") != "Bearer test" || r.URL.Query().Get("songId") != id || len(r.URL.Query()) != 1 {
			return nil, fmt.Errorf("曲目请求不匹配")
		}
		status, raw := 200, `{"text":"[00:01]第一句","format":"lrc"}`
		switch r.URL.Path {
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
	v.settingsError = ui.NewSignal(playbackSettingsFailure{})
	v.startupUpdate = ui.NewSignal[*appUpdateInfo](nil)
	v.songMenu = ui.NewSignal[*songActions](nil)
	v.favoritesRevision = ui.NewSignal(0)
	v.trackCommandPending = ui.NewSignal(false)
	v.nativeOpening = ui.NewSignal(false)
	v.sourceRemoval = ui.NewSignal("")
	v.queueAdded = make(map[string]song)
	v.viewContext = context.Background()
	return &v
}

func TestDesktopLyricsContinuousScroll(t *testing.T) {
	lines := make([]lyricLine, 60)
	for i := range lines {
		lines[i] = lyricLine{Text: fmt.Sprintf("测试歌词第%02d行", i), MS: int64(i * 500)}
	}
	pos := ui.NewSignal[int64](10000)
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.RGB(0, 0, 0))).Children(func() {
			lyricsView(lines, pos.Get, func() bool { return true }, func() playbackSettings { return playbackSettings{} },
				func() s.Color { return s.RGB(255, 255, 255) }, nil, func(int64) {})
		})
	}, 520, 570)
	defer checkAndCloseUI(t, tt)
	tt.Advance(1500 * time.Millisecond)
	tt.MoveTo(ui.Point{X: 450, Y: 200})
	tt.Advance(250 * time.Millisecond)
	if tt.Image().RGBAAt(450, 200).R != 0 {
		t.Error("鼠标停留时歌词行不应出现整块亮色底纹")
	}
	first, ok := tt.Find(lines[21].Text)
	if !ok {
		t.Fatal("未找到下一行歌词")
	}
	prevY := first.Y
	for frame := range 90 {
		pos.Set(10500 + int64(frame*16))
		tt.Frame()
		row, ok := tt.Find(lines[21].Text)
		if !ok || row.Y > prevY+1 || prevY-row.Y > 10 {
			t.Fatalf("第 %d 帧歌词跳动 %.1f → %.1f", frame, prevY, row.Y)
		}
		prevY = row.Y
		for i := 22; i <= 29; i++ {
			next, ok := tt.Find(lines[i].Text)
			if !ok || next.Y >= 570 {
				break
			}
			if next.Y < row.Y+row.H-1 {
				t.Fatalf("第 %d 帧第 %d 行与上一行重叠，间距 %.1f，行高 %.1f", frame, i, next.Y-row.Y, row.H)
			}
			row = next
		}
	}
	if first.Y-prevY < 2*first.H {
		t.Fatal("连续换行未带动歌词上移")
	}
}

func TestDesktopKeyboardAndMenu(t *testing.T) {
	v := newDetailTestScreen(t)
	v.windowMaximized = ui.NewSignal(false)
	v.requests = make(chan command, 1)
	tt := ui.NewTester(v.content, 1200, 760)
	defer checkAndCloseUI(t, tt)
	tt.SetSystemMenus(true)
	tt.Advance(time.Second)
	if err := tt.Click("曲库"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyUp)
	tt.Advance(time.Second)
	if _, ok := tt.Find("猜你喜欢"); !ok {
		t.Fatal("侧栏方向键没有切回首页", tt.Texts())
	}
	tt.Key(ui.Ctrl, ui.Key2)
	tt.Advance(time.Second)
	if err := tt.RightClick("冬雪"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("播放"); err != nil {
		t.Fatal(err, tt.Menu())
	}
	select {
	case cmd := <-v.requests:
		if cmd.path != "/player/play" || cmd.body.(map[string]string)["songId"] != "b" {
			t.Fatal(cmd)
		}
	default:
		t.Fatal("右键菜单未播放所选歌曲")
	}
	v.busy.Set(false)
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Advance(time.Second)
	if !tt.Focused("搜索关键词") {
		t.Fatal("快捷搜索未聚焦输入框", tt.Texts())
	}
	tt.Key(ui.Ctrl, ui.Key2)
	tt.Advance(time.Second)
	if _, ok := tt.Find("冬雪"); !ok {
		t.Fatal("无法从搜索框切回曲库")
	}
}

func TestDesktopLayout(t *testing.T) {
	v := newDetailTestScreen(t)
	v.windowMaximized = ui.NewSignal(false)
	tt := ui.NewTester(v.content, 1200, 760)
	defer checkAndCloseUI(t, tt)
	tt.Advance(time.Second)
	img := tt.Image()
	if img.RGBAAt(4, 2) != img.RGBAAt(4, 48) {
		t.Error("标题栏与页面背景不一致")
	}
	if tab, ok := tt.Find("曲库"); !ok || tab.X >= 184 || tab.Y >= 300 {
		t.Fatalf("未显示侧栏 %+v", tab)
	}
	for _, label := range []string{"上一首", "播放进度", "下一首"} {
		if r, ok := tt.Find(label); !ok || r.Y < 680 {
			t.Errorf("桌面播放栏缺少 %s %+v", label, r)
		}
	}
	if err := tt.Click("曲库"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if r, ok := tt.Find("冬雪"); !ok || r.X < 184 {
		t.Fatalf("曲库布局错误 %+v", r)
	}
	tt.Resize(500, 700)
	tt.Advance(time.Second)
	if _, ok := tt.Find("下一首"); ok {
		t.Error("窄窗口仍在显示桌面播放栏")
	}
	if _, ok := tt.Find("冬雪"); !ok {
		t.Error("调整宽度后丢失当前页面")
	}
	tt.Resize(1200, 760)
	tt.Advance(time.Second)
	if err := tt.Click("播放详情"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	img = tt.Image()
	// 流光背景本身有渐变，检查标题栏交界处是否存在突变。
	a, b := img.RGBAAt(4, desktopTitleBarHeight-1), img.RGBAAt(4, desktopTitleBarHeight)
	if math.Abs(float64(a.R)-float64(b.R)) > 2 || math.Abs(float64(a.G)-float64(b.G)) > 2 || math.Abs(float64(a.B)-float64(b.B)) > 2 {
		t.Error("播放背景未延伸至标题栏")
	}
	if _, ok := tt.Find("关闭窗口"); !ok {
		t.Error("播放时丢失窗口控件")
	}
}

func TestDetailRoundTrip(t *testing.T) {
	v := newDetailTestScreen(t)
	tt := ui.NewTester(v.content, 320, 540)
	defer checkAndCloseUI(t, tt)
	tt.SetInsets(36, 0, 24, 0)
	home := tt.Image()
	if home.RGBAAt(8, 1) != home.RGBAAt(8, 38) {
		t.Errorf("首页背景应延伸到状态栏，实际为 %v 和 %v", home.RGBAAt(8, 1), home.RGBAAt(8, 38))
	}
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
	tt.Advance(playerOpenAnimation.Duration)
	checkPlayerHeadingAndControls(t, tt, v)
	full := tt.Image()
	if heading, ok := tt.Find("春雨"); !ok || heading.Y < 36 {
		t.Errorf("播放标题应避开状态栏，实际位置 %+v", heading)
	}
	tt.SetInsets(0, 0, 0, 0)
	withoutBars := tt.Image()
	for _, y := range []int{1, 35, 516, 538} {
		if got, want := full.RGBAAt(8, y), withoutBars.RGBAAt(8, y); got != want {
			t.Errorf("系统栏不应截断播放背景，y=%d 处颜色为 %v，预期 %v", y, got, want)
		}
	}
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
	if _, visible := tt.Find("第一句"); visible {
		t.Error("返回封面后不应残留歌词")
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

func checkPlayerHeadingAndControls(t *testing.T, tt *ui.Tester, v *screen) {
	t.Helper()
	original := v.player.Peek()
	current := original
	track := *original.Song
	track.Title = "长标题测试：从第一段一直滚动到最后一段"
	track.Artist = "第一位演唱者、第二位演唱者、第三位演唱者"
	current.Song = &track
	v.player.Set(current)
	tt.Advance(300 * time.Millisecond)
	for _, label := range []string{track.Title, track.Artist} {
		r, ok := tt.Find(label)
		if !ok || r.X < 23 || r.X+r.W > 320-24-40 {
			t.Fatalf("长文本应为收藏按钮保留空间：%q %+v", label, r)
		}
	}
	for _, height := range []float32{480, 680, 820} {
		tt.Resize(360, height)
		tt.Advance(500 * time.Millisecond)
		play, ok := tt.Find("继续")
		more, found := tt.Find("更多歌曲操作")
		if !ok || !found || more.Y+more.H > height-24 || math.Abs(float64(play.X+play.W/2-180)) > 1 {
			t.Fatalf("高度 %.0f 时播放键应居中、更多按钮应避开手势条：%+v %+v", height, play, more)
		}
		width := map[float32]float32{480: 260, 680: 280, 820: 312}[height]
		for i, label := range []string{"列表循环，点击切换为单曲循环", "顺序播放，点击切换为随机播放", "播放队列", "更多歌曲操作"} {
			button, ok := tt.Find(label)
			wantX := (360-width)/2 + float32(i)*(width-40)/3
			if !ok || button.W != 40 || button.H != 40 || button.Y != more.Y || math.Abs(float64(button.X-wantX)) > 1 {
				t.Fatalf("高度 %.0f 时底栏应等距排列，%s 预期横坐标 %.1f，实际 %+v", height, label, wantX, button)
			}
		}
	}
	v.player.Set(original)
	tt.Resize(320, 540)
	tt.Advance(500 * time.Millisecond)
}
