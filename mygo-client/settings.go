package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type playbackQuality struct{ Key, Label string }

type playbackSettings struct {
	Quality                                 string
	Qualities                               []playbackQuality
	MiniLyrics, Translation, Romanization   bool
	Android, AudioFocus, NotificationLyrics bool
	CoverContentColor                       bool
}

func (v *screen) settingsScreen(router *ui.Router) {
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Button("返回").Style(flatControl()).OnClick(router.Back)
		ui.Text("设置").Style(s.FontSize(18), s.FontWeight(s.Semibold))
	})
	ui.DynamicOn(func() bool { return router.Path() == "/settings" }, func(visible bool) {
		if !visible {
			return
		}
		loadExplorePart("/settings/playback", func(ctx context.Context, path string) (playbackSettings, error) {
			var data playbackSettings
			err := call(ctx, path, nil, &data)
			return data, err
		}, v.playbackSettingsForm)
	})
}

func (v *screen) playbackSettingsForm(initial playbackSettings) {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	ui.Effect(func() { v.preferences.Set(initial) })
	saving := ui.NewSignal(false)
	status := ui.NewSignal("")
	qualityDialog := ui.NewSignal[*struct{}](nil)
	save := func(key string, value any) {
		if saving.Get() {
			return
		}
		saving.Set(true)
		status.Set("")
		go func() {
			request, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			var result playbackSettings
			err := call(request, "/settings/playback", map[string]any{"key": key, "value": value}, &result)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				saving.Set(false)
				if err != nil {
					status.Set(err.Error())
					return
				}
				v.preferences.Set(result)
			})
		}()
	}
	qualityLabel := func() string {
		prefs := v.preferences.Get()
		for _, quality := range prefs.Qualities {
			if prefs.Quality == quality.Key {
				return quality.Label
			}
		}
		return initial.Quality
	}
	switchRow := func(title, key string, read func(playbackSettings) bool) {
		enabled := func() bool { return read(v.preferences.Get()) }
		ui.Row().Style(s.Width(s.Fill), s.Height(46), s.Align(s.Center), s.Padding(0, 12)).Children(func() {
			ui.Text(title).Style(s.Grow(1))
			ui.Button(func() string {
				if enabled() {
					return "开启"
				}
				return "关闭"
			}).Label(func() string {
				if enabled() {
					return title + "，点击关闭"
				}
				return title + "，点击开启"
			}).Style(flatControl()).Disabled(saving.Get).OnClick(func() { save(key, !enabled()) })
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Overflow(s.ScrollY), s.Padding(0, 16, 16, 16), s.Gap(8)).Children(func() {
		ui.Text("播放").Style(s.FontSize(15), s.FontWeight(s.Semibold))
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(46), s.Align(s.Center), s.Padding(0, 12)).Children(func() {
				ui.Text("在线播放音质").Style(s.Grow(1))
				ui.Button(qualityLabel).Label("选择在线播放音质").Style(flatControl()).Disabled(saving.Get).
					OnClick(func() { qualityDialog.Set(&struct{}{}) })
			})
			if initial.Android {
				switchRow("音频焦点", "audioFocus", func(p playbackSettings) bool { return p.AudioFocus })
			}
		})
		ui.Text("歌词").Style(s.FontSize(15), s.FontWeight(s.Semibold))
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
			switchRow("播放控件歌词", "miniLyrics", func(p playbackSettings) bool { return p.MiniLyrics })
			if initial.Android {
				switchRow("通知栏歌词", "notificationLyrics", func(p playbackSettings) bool { return p.NotificationLyrics })
			}
			switchRow("显示歌词翻译", "translation", func(p playbackSettings) bool { return p.Translation })
			switchRow("显示歌词音译", "romanization", func(p playbackSettings) bool { return p.Romanization })
		})
		ui.Text("外观").Style(s.FontSize(15), s.FontWeight(s.Semibold))
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
			switchRow("封面强调色", "coverContentColor", func(p playbackSettings) bool { return p.CoverContentColor })
		})
		ui.Dynamic(func() { chartMessage(status.Get()) })
	})
	ui.DialogFor(qualityDialog, func(_ *struct{}, panel ui.Element) {
		panel.Label("在线播放音质").Children(func() {
			ui.Text("在线播放音质").Style(s.FontSize(18), s.FontWeight(s.Semibold))
			ui.List(initial.Qualities, func(quality playbackQuality) string { return quality.Key }, func(quality playbackQuality, _ ui.ListRow) {
				ui.Button(quality.Label).Style(flatControl(), s.Width(s.Fill), s.Height(40)).OnClick(func() {
					qualityDialog.Set(nil)
					if v.preferences.Get().Quality != quality.Key {
						save("quality", quality.Key)
					}
				})
			}).RowHeight(40).Style(s.Width(s.Fill), s.Height(280))
			ui.Button("取消").Style(flatControl()).OnClick(func() { qualityDialog.Set(nil) })
		})
	})
}
