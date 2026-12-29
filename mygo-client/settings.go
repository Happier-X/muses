package main

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type playbackQuality struct{ Key, Label string }

type playbackSettingsFailure struct {
	key     string
	message string
	reload  bool
}

type playbackSettings struct {
	Quality                                 string
	Qualities                               []playbackQuality
	MiniLyrics, Translation, Romanization   bool
	Android, AudioFocus, NotificationLyrics bool
	CoverContentColor                       bool
	DesktopLyrics, DesktopLocked            bool
	DesktopFontSize                         int
	DesktopColor                            uint32
}

// 同步结果属于整个窗口。保存本地设置时暂停读取，保存结束后只重读最近一次同步。
func (v *screen) watchSyncedPlaybackSettings(read func(context.Context, *playbackSettings) error) {
	view := ui.Current()
	pending := ui.NewSignal[int64](0)
	v.pendingSettingsSync = pending
	ui.Watch(func() int64 {
		last := pending.Get()
		if last == 0 || v.settingsBusy.Get() {
			return 0
		}
		return last
	}, func(last, _ int64) {
		if last == 0 {
			return
		}
		ctx, cancel := context.WithCancel(v.viewContext)
		ui.OnCleanup(cancel)
		go func() {
			request, stop := context.WithTimeout(ctx, 8*time.Second)
			defer stop()
			var prefs playbackSettings
			err := read(request, &prefs)
			view.Post(func() {
				if ctx.Err() != nil || pending.Peek() != last || v.settingsBusy.Peek() {
					return
				}
				if err == nil {
					v.acceptPlaybackSettings(prefs)
				}
				pending.Set(0)
			})
		}()
	})
}

func (v *screen) acceptPlaybackSettings(prefs playbackSettings) {
	v.settingsRevision++
	v.preferences.Set(prefs)
	if v.settingsError.Peek().reload {
		v.settingsError.Set(playbackSettingsFailure{})
	}
}

func (v *screen) savePlaybackSetting(key string, value any) {
	permission := key == "desktopLyrics" && value == true && v.preferences.Peek().Android
	v.runPlaybackSettings(key, func(ctx context.Context) error {
		if !permission {
			request, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			ctx = request
		}
		return writePlaybackSetting(ctx, key, value)
	}, readPlaybackSettings)
}

func (v *screen) reloadPlaybackSettings() {
	v.runPlaybackSettings(v.settingsError.Peek().key, nil, readPlaybackSettings)
}

// 只重读时不重复提交写入，也不重新申请安卓悬浮窗权限。
func (v *screen) runPlaybackSettings(key string, write func(context.Context) error, read func(context.Context, *playbackSettings) error) {
	if v.settingsBusy.Peek() || v.viewContext.Err() != nil {
		return
	}
	v.settingsRevision++
	v.settingsBusy.Set(true)
	v.settingsError.Set(playbackSettingsFailure{})
	go func() {
		var err error
		if write != nil {
			err = write(v.viewContext)
		}
		var result playbackSettings
		refresh := err == nil
		if refresh && v.viewContext.Err() == nil {
			request, cancel := context.WithTimeout(v.viewContext, 8*time.Second)
			err = read(request, &result)
			cancel()
		}
		v.settingsPost(func() {
			if v.viewContext.Err() != nil {
				return
			}
			if err != nil && refresh {
				v.settingsError.Set(playbackSettingsFailure{key: key, message: "播放设置已提交，读取最新设置失败", reload: true})
			} else if err != nil {
				v.settingsError.Set(playbackSettingsFailure{key: key, message: err.Error()})
			} else {
				v.acceptPlaybackSettings(result)
			}
			v.settingsBusy.Set(false)
		})
	}()
}

func (v *screen) applyInitialPlaybackSettings(revision uint64, initial playbackSettings) {
	if v.viewContext.Err() == nil && revision == v.settingsRevision && !v.settingsBusy.Peek() {
		v.acceptPlaybackSettings(initial)
	}
}

func (v *screen) settingsScreen(router *ui.Router, scroll *ui.ScrollState) {
	ui.Row().Style(s.Width(s.Fill), s.Height(52), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
		mediaButton(func() string { return "返回" }, func() *ui.SVG { return backIcon }, 40, 22, func() bool { return false }, router.Back)
		ui.Text("设置").Style(s.Grow(1), s.FontSize(20), s.FontWeight(s.Semibold))
	})
	ui.DynamicOn(func() bool { return router.Path() == "/settings" }, func(visible bool) {
		if !visible {
			return
		}
		revision := v.settingsRevision
		loadExplorePart("/settings/playback", func(ctx context.Context, path string) (playbackSettings, error) {
			var data playbackSettings
			err := readPlaybackSettings(ctx, &data)
			return data, err
		}, func(initial playbackSettings) {
			ui.Current().Post(func() { v.applyInitialPlaybackSettings(revision, initial) })
			v.playbackSettingsForm(router, initial, scroll)
		})
	})
}

func (v *screen) playbackSettingsForm(router *ui.Router, initial playbackSettings, scroll *ui.ScrollState) {
	saving := v.settingsBusy
	save := v.savePlaybackSetting
	aiSummary := ui.NewAsync(func() string { return aiSettings },
		func(ctx context.Context, path string) (string, error) {
			request, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			data, err := loadRecommendationConfig(request, path)
			if err != nil || !data.HasKey {
				return "未配置", nil
			}
			if name := strings.TrimSpace(data.ServiceName); name != "" {
				return name, nil
			}
			return "已配置", nil
		})
	switchRow := func(title, summary, key string, read func(playbackSettings) bool) {
		settingSwitchSummary(title, summary, func() bool { return read(v.preferences.Get()) }, saving.Get, func(on bool) { save(key, on) })
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Overflow(s.Scroll), s.PaddingBottom(16)).TrackScroll(scroll).Children(func() {
		settingsGroup("播放", func() {
			if initial.Android {
				switchRow("音频焦点", "关闭后可与其他应用同时播放", "audioFocus", func(p playbackSettings) bool { return p.AudioFocus })
			}
			switchRow("播放控件歌词", "", "miniLyrics", func(p playbackSettings) bool { return p.MiniLyrics })
			if initial.Android {
				switchRow("通知栏歌词", "", "notificationLyrics", func(p playbackSettings) bool { return p.NotificationLyrics })
			}
			switchRow("桌面歌词", "", "desktopLyrics", func(p playbackSettings) bool { return p.DesktopLyrics })
			switchRow("锁定桌面歌词", "锁定后点击穿透，解锁后可拖动", "desktopLocked", func(p playbackSettings) bool { return p.DesktopLocked })
			switchRow("封面强调色", "播放页文字与图标跟随封面取色", "coverContentColor", func(p playbackSettings) bool { return p.CoverContentColor })
			switchRow("显示歌词翻译", "", "translation", func(p playbackSettings) bool { return p.Translation })
			switchRow("显示歌词注音", "显示行音译与逐字注音", "romanization", func(p playbackSettings) bool { return p.Romanization })
		})
		ui.Dynamic(func() {
			failure := v.settingsError.Get()
			chartMessage(failure.message)
			if failure.reload {
				ui.Button("重新读取播放设置").Style(flatControl()).OnClick(v.reloadPlaybackSettings)
			}
		})
		settingsGroup("音源", builtinLxSetting)
		settingsGroup("下载", downloadPreferencesRows)
		settingsGroup("数据同步", func() {
			mineLinkSummary(router, "WebDAV 同步", func() string { return "同步应用数据" }, "/webdav-sync")
		})
		settingsGroup("AI 服务", func() {
			mineLinkSummary(router, "AI 服务", aiSummary.Get, "/recommendation-settings")
		})
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 12, 0), s.Gap(8)).Children(func() {
			appUpdateSettings()
			feedbackSettings()
		})
	})
}

func settingSwitch(title string, enabled, blocked func() bool, change func(bool)) {
	settingSwitchSummary(title, "", enabled, blocked, change)
}

func settingSwitchSummary(title, summary string, enabled, blocked func() bool, change func(bool)) {
	settingSwitchRow(title, func() {
		if summary != "" {
			ui.Text(summary).Style(settingSummaryStyle)
		}
	}, enabled, blocked, change)
}

var settingSummaryStyle = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))

func settingSwitchRow(title string, summary func(), enabled, blocked func() bool, change func(bool)) {
	on := ui.NewSignal(ui.Untrack(enabled))
	type switchState struct{ enabled, blocked bool }
	ui.Watch(func() switchState { return switchState{enabled(), blocked()} }, func(value, _ switchState) {
		if !value.blocked {
			on.Set(value.enabled)
		}
	})
	ui.Switch(on, "").Label(title).Disabled(blocked).
		Style(s.Width(s.Fill), s.Height(s.Auto), s.MinHeight(52), s.Reverse(true), s.Padding(0, 16), s.Gap(8)).
		OnChange(func() { change(on.Peek()) }).Children(func() {
		ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(3)).Children(func() {
			ui.Text(title).Style(s.FontSize(16))
			summary()
		})
	})
}

type builtinLxPreferences struct {
	Enabled bool
	Status  string
}

func hostBuiltinLxStatus(ctx context.Context, enabled *bool) (builtinLxPreferences, error) {
	var args any
	if enabled != nil {
		args = map[string]bool{"enabled": *enabled}
	}
	var data builtinLxPreferences
	err := call(ctx, lxBuiltinsPath, args, &data)
	return data, err
}

func builtinLxSetting() {
	builtinLxControl(builtinLxStatus)
}

func builtinLxControl(request func(context.Context, *bool) (builtinLxPreferences, error)) {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	view := ui.Current()
	preferences := ui.NewSignal(builtinLxPreferences{})
	loaded := ui.NewSignal(false)
	saving := ui.NewSignal(false)
	failure := ui.NewSignal("")

	// 读取状态不锁定开关。保存期间暂停查询，避免旧结果覆盖用户选择。
	watchVisibleProgress(ctx, 5*time.Second, 15*time.Second, func() bool {
		if saving.Get() {
			return false
		}
		if !loaded.Get() {
			return failure.Get() == ""
		}
		return preferences.Get().Enabled
	}, func(ctx context.Context) (builtinLxPreferences, error) {
		return request(ctx, nil)
	}, func(data builtinLxPreferences, err error) {
		if err == nil {
			preferences.Set(data)
			loaded.Set(true)
		} else if !loaded.Peek() {
			failure.Set(err.Error())
		}
	})
	save := func(enabled bool) {
		if saving.Peek() || ctx.Err() != nil {
			return
		}
		saving.Set(true)
		failure.Set("")
		go func() {
			write, stop := context.WithTimeout(ctx, 15*time.Second)
			defer stop()
			data, err := request(write, &enabled)
			view.Post(func() {
				if ctx.Err() != nil {
					return
				}
				if err == nil {
					preferences.Set(data)
				} else {
					failure.Set(err.Error())
				}
				saving.Set(false)
			})
		}()
	}
	ui.DynamicOn(loaded.Get, func(ready bool) {
		if !ready {
			ui.Dynamic(func() {
				if message := failure.Get(); message != "" {
					chartMessage(message)
					ui.Button("重试").Style(flatControl()).OnClick(func() { failure.Set("") })
				} else {
					chartMessage("正在读取音源设置…")
				}
			})
			return
		}
		summary := ui.NewMemo(func() string {
			data := preferences.Get()
			if !data.Enabled {
				return "关闭后仅使用自行导入的 LX 音源"
			}
			return data.Status
		})
		settingSwitchRow("使用内置 LX 音源", func() {
			ui.Show(func() bool { return summary.Get() != "" }, func() {
				ui.Text(summary.Get).Style(settingSummaryStyle)
			})
		}, func() bool { return preferences.Get().Enabled }, saving.Get, save)
		ui.Dynamic(func() { chartMessage(failure.Get()) })
	})
}
