package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const webdavSyncPath = "/settings/webdav-sync"

type webdavSyncSelection struct {
	Preferences, Sources, History, Stats bool
}

type webdavSyncState struct {
	Config    struct{ URL, Username, Directory string }
	Selection webdavSyncSelection
	Status    string
	LastSync  int64
	Busy      bool
}

func (v *screen) webdavSyncScreen(router *ui.Router) {
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Align(s.Center), s.Padding(0, 16), s.Gap(12)).Children(func() {
		ui.Button("返回").Style(flatControl()).OnClick(router.Back)
		ui.Text("WebDAV 同步").Style(s.FontSize(18), s.FontWeight(s.Semibold))
	})
	ui.DynamicOn(func() bool { return router.Path() == "/webdav-sync" }, func(visible bool) {
		if !visible {
			return
		}
		loadExplorePart(webdavSyncPath, func(ctx context.Context, path string) (webdavSyncState, error) {
			var state webdavSyncState
			err := call(ctx, path, nil, &state)
			return state, err
		}, v.webdavSyncForm)
	})
}

func (v *screen) webdavSyncForm(initial webdavSyncState) {
	ctx, cancel := context.WithCancel(v.viewContext)
	ui.OnCleanup(cancel)
	view := ui.Current()
	result := ui.NewSignal(initial)
	working := ui.NewSignal(false)
	fault := ui.NewSignal("")
	server := ui.NewSignal(initial.Config.URL)
	username := ui.NewSignal(initial.Config.Username)
	directory := ui.NewSignal(initial.Config.Directory)
	password := ui.NewSignal("")
	blocked := func() bool { return working.Get() || result.Get().Busy }
	send := func(body map[string]any) {
		if working.Get() {
			return
		}
		working.Set(true)
		go func() {
			request, stop := context.WithTimeout(ctx, 10*time.Second)
			defer stop()
			var data webdavSyncState
			var payload any
			if body != nil {
				payload = body
			}
			err := call(request, webdavSyncPath, payload, &data)
			view.Post(func() {
				if ctx.Err() != nil {
					return
				}
				working.Set(false)
				if err != nil {
					fault.Set(err.Error())
					return
				}
				fault.Set("")
				if body["action"] == "test" || body["action"] == "sync" {
					password.Set("")
				}
				result.Set(data)
				v.refreshAfterWebDavSync(data.LastSync)
			})
		}()
	}
	view.Post(func() {
		if ctx.Err() == nil {
			v.refreshAfterWebDavSync(initial.LastSync)
		}
	})
	var cancelPoll func()
	var poll func()
	poll = func() {
		if result.Peek().Busy {
			send(nil)
		}
		cancelPoll = view.After(2*time.Second, poll)
	}
	cancelPoll = view.After(2*time.Second, poll)
	ui.OnCleanup(func() { cancelPoll() })
	run := func(action string) {
		if blocked() {
			return
		}
		send(map[string]any{
			"action": action, "url": strings.TrimSpace(server.Get()), "username": strings.TrimSpace(username.Get()),
			"directory": strings.TrimSpace(directory.Get()), "password": password.Get(),
		})
	}
	canConnect := func() bool {
		address, name := strings.TrimSpace(server.Get()), strings.TrimSpace(username.Get())
		config := result.Get().Config
		return address != "" && name != "" && (password.Get() != "" || address == config.URL && name == config.Username)
	}
	canSync := func() bool {
		selection := result.Get().Selection
		return selection.Preferences || selection.Sources || selection.History || selection.Stats
	}
	field := s.Of(s.Width(s.Fill), s.Height(42))
	ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Overflow(s.ScrollY), s.Padding(0, 16, 16, 16), s.Gap(12)).Children(func() {
		ui.Text("连接配置").Style(s.FontWeight(s.Semibold))
		ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(8), s.Radius(12), s.Background(s.Palette.Surface)).Children(func() {
			for _, item := range []struct {
				label, hint string
				value       *ui.Signal[string]
			}{
				{"WebDAV 地址", "https://example.com/dav", server},
				{"账号", "WebDAV 账号", username},
				{"密码", "留空沿用此账号已保存的密码", password},
				{"同步目录", "MusesSync", directory},
			} {
				ui.Text(item.label).Style(s.FontSize(13))
				ui.TextInput(item.value).Label(item.label).Placeholder(item.hint).
					Password(item.value == password).ReadOnly(blocked).Style(field)
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Button("测试连接").Style(flatControl()).Disabled(func() bool { return blocked() || !canConnect() }).
					OnClick(func() { run("test") })
				ui.Button("立即同步").Disabled(func() bool { return blocked() || !canConnect() || !canSync() }).
					OnClick(func() { run("sync") })
			})
		})
		ui.Dynamic(func() {
			if err := fault.Get(); err != "" {
				chartMessage(err)
			} else {
				chartMessage(result.Get().Status)
			}
			if last := result.Get().LastSync; last > 0 {
				chartMessage("上次同步 " + time.UnixMilli(last).Local().Format("2006-01-02 15:04"))
			}
		})
		ui.Text("同步内容").Style(s.FontWeight(s.Semibold))
		ui.Column().Style(s.Width(s.Fill), s.Radius(12), s.Background(s.Palette.Surface)).Children(func() {
			for _, item := range []struct {
				label, key string
				enabled    func(webdavSyncSelection) bool
			}{
				{"应用设置", "preferences", func(s webdavSyncSelection) bool { return s.Preferences }},
				{"音源", "sources", func(s webdavSyncSelection) bool { return s.Sources }},
				{"播放历史", "history", func(s webdavSyncSelection) bool { return s.History }},
				{"听歌统计", "stats", func(s webdavSyncSelection) bool { return s.Stats }},
			} {
				enabled := func() bool { return item.enabled(result.Get().Selection) }
				ui.Row().Style(s.Width(s.Fill), s.Height(46), s.Align(s.Center), s.Padding(0, 12)).Children(func() {
					ui.Text(item.label).Style(s.Grow(1))
					ui.Button(func() string {
						if enabled() {
							return "开启"
						}
						return "关闭"
					}).Label(item.label).Style(flatControl()).Disabled(blocked).
						OnClick(func() { send(map[string]any{"action": "select", "content": item.key, "enabled": !enabled()}) })
				})
			}
		})
	})
}

func (v *screen) refreshAfterWebDavSync(last int64) {
	if last <= v.lastSyncSeen {
		return
	}
	v.lastSyncSeen = last
	select {
	case v.reload <- struct{}{}:
	default:
	}
	go func() {
		ctx, cancel := context.WithTimeout(v.viewContext, 8*time.Second)
		defer cancel()
		var prefs playbackSettings
		if call(ctx, "/settings/playback", nil, &prefs) == nil {
			mygo.RunOnMain(func() {
				if v.viewContext.Err() == nil && !v.settingsBusy.Get() && last == v.lastSyncSeen {
					v.preferences.Set(prefs)
				}
			})
		}
	}()
}
