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
	Preferences bool `json:"preferences"`
	Sources     bool `json:"sources"`
	History     bool `json:"history"`
	Stats       bool `json:"stats"`
}

type webdavSyncState struct {
	Config    syncConfig
	Selection webdavSyncSelection
	Status    string
	LastSync  int64
	Busy      bool
}

func (v *screen) webdavSyncScreen(router *ui.Router, scroll *ui.ScrollState) {
	toolTopBar(router, "WebDAV 同步", nil, nil)
	ui.DynamicOn(func() bool { return router.Path() == "/webdav-sync" }, func(visible bool) {
		if !visible {
			return
		}
		loadExplorePart(webdavSyncPath, func(ctx context.Context, path string) (webdavSyncState, error) {
			return requestDataSync(ctx, nil)
		}, func(initial webdavSyncState) { v.webdavSyncForm(initial, scroll) })
	})
}

// 状态查询独立于同步任务。每次恢复可见时立即读取，上一轮返回后再计时。
func watchWebDAVSync(ctx context.Context, busy func() bool, read func(context.Context) (webdavSyncState, error), apply func(webdavSyncState, error)) {
	view := ui.Current()
	hidden := view.WindowHidden()
	ui.Watch(func() bool { return !hidden.Get() && busy() }, func(active, _ bool) {
		if !active {
			return
		}
		session, cancel := context.WithCancel(ctx)
		cancelTimer := func() {}
		ui.OnCleanup(func() {
			cancel()
			cancelTimer()
		})
		var poll func()
		poll = func() {
			if session.Err() != nil {
				return
			}
			go func() {
				request, stop := context.WithTimeout(session, 10*time.Second)
				defer stop()
				data, err := read(request)
				view.Post(func() {
					if session.Err() != nil {
						return
					}
					cancelTimer = view.After(2*time.Second, poll)
					apply(data, err)
				})
			}()
		}
		poll()
	})
}

func (v *screen) webdavSyncForm(initial webdavSyncState, scroll *ui.ScrollState) {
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
	update := func(data webdavSyncState, err error) {
		if err != nil {
			detail := err.Error()
			const invalidConfig = "配置保存失败，请检查地址、账号、密码和目录"
			if strings.HasSuffix(detail, invalidConfig) {
				detail = invalidConfig
			}
			fault.Set(detail)
			return
		}
		fault.Set("")
		result.Set(data)
		v.refreshAfterWebDavSync(data.LastSync)
	}
	send := func(body map[string]any) {
		if blocked() {
			return
		}
		working.Set(true)
		go func() {
			request, stop := context.WithTimeout(ctx, 10*time.Second)
			defer stop()
			data, err := requestDataSync(request, body)
			view.Post(func() {
				if ctx.Err() != nil {
					return
				}
				working.Set(false)
				if err == nil && (body["action"] == "test" || body["action"] == "sync") {
					server.Set(data.Config.URL)
					username.Set(data.Config.Username)
					directory.Set(data.Config.Directory)
					password.Set("")
				}
				update(data, err)
			})
		}()
	}
	view.Post(func() {
		if ctx.Err() == nil {
			v.refreshAfterWebDavSync(initial.LastSync)
		}
	})
	watchWebDAVSync(ctx, func() bool { return result.Get().Busy }, func(request context.Context) (webdavSyncState, error) {
		return requestDataSync(request, nil)
	}, update)
	run := func(action string) {
		send(map[string]any{
			"action": action, "url": strings.TrimSpace(server.Get()), "username": strings.TrimSpace(username.Get()),
			"directory": strings.TrimSpace(directory.Get()), "password": password.Get(),
		})
	}
	canSync := func() bool {
		selection := result.Get().Selection
		return selection.Preferences || selection.Sources || selection.History || selection.Stats
	}
	field := s.Of(s.Width(s.Fill), s.Height(42))
	ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Overflow(s.Scroll), s.PaddingBottom(16)).TrackScroll(scroll).Children(func() {
		settingsGroup("连接配置", func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(8)).Children(func() {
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
					if item.value == password {
						passwordInput(password, item.label, func() string { return item.hint }, blocked, field)
					} else {
						ui.TextInput(item.value).Placeholder(item.hint).ReadOnly(blocked).Label(item.label).Style(field)
					}
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.Button("测试连接").Style(flatControl(), s.Width(0), s.Grow(1)).Disabled(blocked).
						OnClick(func() { run("test") })
					ui.PrimaryButton(func() string {
						if blocked() {
							return "正在处理…"
						}
						return "立即同步"
					}).Style(s.Width(0), s.Grow(1)).Disabled(func() bool { return blocked() || !canSync() }).
						OnClick(func() { run("sync") })
				})
			})
		})
		ui.Dynamic(func() {
			if err := fault.Get(); err != "" {
				chartMessage(err)
			} else {
				chartMessage(result.Get().Status)
			}
			if last := result.Get().LastSync; last > 0 {
				chartMessage("上次同步：" + time.UnixMilli(last).Local().Format("2006-01-02 15:04"))
			}
		})
		settingsGroup("同步内容", func() {
			for _, item := range []struct {
				label, key string
				enabled    func(webdavSyncSelection) bool
			}{
				{"应用设置", "preferences", func(s webdavSyncSelection) bool { return s.Preferences }},
				{"音源", "sources", func(s webdavSyncSelection) bool { return s.Sources }},
				{"播放历史", "history", func(s webdavSyncSelection) bool { return s.History }},
				{"听歌统计", "stats", func(s webdavSyncSelection) bool { return s.Stats }},
			} {
				settingSwitch(item.label, func() bool { return item.enabled(result.Get().Selection) }, blocked, func(on bool) {
					send(map[string]any{"action": "select", "content": item.key, "enabled": on})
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
		if readPlaybackSettings(ctx, &prefs) == nil {
			mygo.RunOnMain(func() {
				if v.viewContext.Err() == nil && !v.settingsBusy.Get() && last == v.lastSyncSeen {
					v.preferences.Set(prefs)
				}
			})
		}
	}()
}
