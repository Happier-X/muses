package main

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSearchQualityRowUpdatesInPlace(t *testing.T) {
	v := &screen{
		preferences:   ui.NewSignalFunc(playbackSettings{}, nil),
		settingsBusy:  ui.NewSignal(false),
		settingsError: ui.NewSignal(playbackSettingsFailure{}),
	}
	builds, saves := 0, 0
	tt := ui.NewTester(func() {
		platform := ui.NewSignal("")
		quality := searchQualityControls{
			options: searchQualityOptions{Quality: "320k", Qualities: []searchQualityOption{
				{Key: "320k", Label: "标准"}, {Key: "flac", Label: "无损", HighTier: true},
			}},
			scroll: ui.NewScrollState(),
			save: func(key string) {
				saves++
				v.preferences.Set(playbackSettings{Quality: key})
			},
		}
		ui.List(func() []searchResultRow {
			builds++
			return v.combinedSearchRows(nil, librarySearchResult{}, false, groupedSearchResults{}, quality, nil, platform, nil)
		}, func(row searchResultRow) string { return row.key }, func(row searchResultRow, _ ui.ListRow) {
			row.show()
		}).Style(s.Width(s.Fill), s.Height(s.Fill))
	}, 420, 640)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	initial := builds
	for _, label := range []string{"标准", "无损", "无损"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if saves != 1 || v.preferences.Peek().Quality != "flac" {
		t.Fatal("重复点击当前音质不应再次保存", saves)
	}
	const hint = "高音质档取决于音源脚本能力，部分加密格式或编码可能无法播放。"
	if _, ok := tt.Find(hint); !ok {
		t.Fatal("切换无损后未显示提示")
	}
	v.settingsError.Set(playbackSettingsFailure{key: "quality", message: "音质回读失败", reload: true})
	tt.Frame()
	if _, ok := tt.Find("重新读取播放设置"); !ok {
		t.Fatal("缺少音质重试入口")
	}
	v.settingsError.Set(playbackSettingsFailure{key: "translation", message: "翻译设置失败", reload: true})
	v.preferences.Set(playbackSettings{Quality: "320k", Translation: true})
	tt.Frame()
	for _, text := range []string{"翻译设置失败", "音质回读失败", "重新读取播放设置", hint} {
		if _, ok := tt.Find(text); ok {
			t.Fatal("音质栏残留了无关内容", text)
		}
	}
	if builds != initial {
		t.Fatal("音质或偏好变化导致搜索结果列表重新生成", initial, builds)
	}
}

func TestPlaybackSettingsReload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := &screen{
			viewContext:   t.Context(),
			preferences:   ui.NewSignalFunc(playbackSettings{Quality: "320k"}, nil),
			settingsBusy:  ui.NewSignal(false),
			settingsError: ui.NewSignal(playbackSettingsFailure{}),
		}
		tt := ui.NewTester(func() { v.settingsPost = ui.Current().Post }, 420, 300)
		defer checkAndCloseUI(t, tt)
		initial := v.settingsRevision
		var reads, writes int
		written := make(chan struct{}, 2)
		write := func(context.Context) error {
			writes++
			// 使用 synctest 虚拟时钟模拟写入接近原来的 12 秒超时。
			<-time.After(11 * time.Second)
			written <- struct{}{}
			return nil
		}
		read := func(ctx context.Context, prefs *playbackSettings) error {
			reads++
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) != 8*time.Second {
				t.Error("回读应有独立的超时")
			}
			if reads == 1 {
				return context.DeadlineExceeded
			}
			prefs.Quality = "flac"
			return nil
		}
		v.runPlaybackSettings("quality", write, read)
		v.runPlaybackSettings("translation", write, read)
		<-written
		flushUI(tt)
		if writes != 1 || !v.settingsError.Peek().reload || v.settingsError.Peek().key != "quality" || v.settingsBusy.Peek() || v.preferences.Peek().Quality != "320k" {
			t.Fatal("回读失败应保留旧值并允许只读重试")
		}
		v.runPlaybackSettings("quality", nil, read)
		flushUI(tt)
		v.applyInitialPlaybackSettings(initial, playbackSettings{Quality: "旧值"})
		if writes != 1 || reads != 2 || v.settingsError.Peek().message != "" || v.preferences.Peek().Quality != "flac" {
			t.Fatal("重试重复写入或迟到的初始设置覆盖了最新音质")
		}
		v.applyInitialPlaybackSettings(v.settingsRevision, playbackSettings{Quality: "hires"})
		if v.preferences.Peek().Quality != "hires" {
			t.Fatal("重新打开设置时应应用最新配置")
		}
		v.runPlaybackSettings("translation", func(context.Context) error { return context.Canceled }, read)
		flushUI(tt)
		if failure := v.settingsError.Peek(); failure.reload || failure.key != "translation" || failure.message == "" || reads != 2 {
			t.Fatal("写入失败不应继续回读")
		}
	})
}
