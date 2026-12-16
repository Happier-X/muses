package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const downloadSettingsPath = "/settings/downloads"

type downloadOption struct{ Key, Label string }

type downloadPreferences struct {
	Directory, Target, TargetLabel, Quality string
	Targets, Qualities                      []downloadOption
}

func downloadSongButton(router *ui.Router, id string) {
	downloadSongAction(router, id, "下载", nil)
}

func downloadSongAction(router *ui.Router, id, title string, onQueued func()) {
	if !strings.HasPrefix(id, "online:") {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	view := ui.Current()
	busy := ui.NewSignal(false)
	ui.Button(title).Label("添加到下载队列").Style(flatControl(), s.FontSize(14)).Disabled(busy.Get).OnClick(func() {
		busy.Set(true)
		go func() {
			request, stop := context.WithTimeout(ctx, 15*time.Second)
			defer stop()
			var result struct{ Message string }
			err := call(request, "/library/download-enqueue", map[string]string{"songId": id}, &result)
			view.Post(func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				if err != nil {
					view.Toast(err.Error())
					return
				}
				view.ToastAction(result.Message, "查看下载", func() {
					if router.Path() != "/downloads" {
						router.Push("/downloads")
					}
				})
				if onQueued != nil {
					onQueued()
				}
			})
		}()
	})
}

func downloadSettingsScreen(router *ui.Router) {
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Button("返回").Style(flatControl()).OnClick(router.Back)
		ui.Text("下载设置").Style(s.FontSize(18), s.FontWeight(s.Semibold))
	})
	ui.DynamicOn(func() bool { return router.Path() == "/download-settings" }, func(visible bool) {
		if !visible {
			return
		}
		loadExplorePart(downloadSettingsPath, func(ctx context.Context, path string) (downloadPreferences, error) {
			var prefs downloadPreferences
			err := call(ctx, path, nil, &prefs)
			return prefs, err
		}, downloadSettingsForm)
	})
}

func downloadSettingsForm(initial downloadPreferences) {
	prefs := ui.NewSignalFunc(initial, nil)
	busy := ui.NewSignal(false)
	status := ui.NewSignal("")
	dialog := ui.NewSignal[*string](nil)
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	save := func(action, value string) {
		if busy.Get() {
			return
		}
		busy.Set(true)
		status.Set("")
		current := prefs.Peek()
		go func() {
			var result downloadPreferences
			var err error
			switch action {
			case "pickDirectory":
				result, err = pickDownloadDirectory(ctx, current)
			case "target":
				// 安卓可能需要等待系统选择器授予目录写权限。
				err = updateDownloadPreferences(ctx, action, value, &result)
			default:
				request, stop := context.WithTimeout(ctx, 12*time.Second)
				defer stop()
				err = updateDownloadPreferences(request, action, value, &result)
			}
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				if err != nil {
					status.Set(err.Error())
				} else {
					prefs.Set(result)
				}
			})
		}()
	}
	row := func(title string, value func() string, action func()) {
		ui.Row().Style(s.Width(s.Fill), s.Height(48), s.Align(s.Center), s.Padding(0, 12), s.Gap(8)).Children(func() {
			ui.Text(title).Style(s.FontSize(14))
			ui.Button(value).Label(title).Style(flatControl(), s.Width(0), s.Grow(1), s.SingleLine(true)).
				Disabled(busy.Get).OnClick(action)
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Overflow(s.ScrollY), s.Padding(0, 16), s.Gap(12)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
			row("保存位置", func() string { return prefs.Get().TargetLabel }, func() { key := "target"; dialog.Set(&key) })
			row("下载品质", func() string {
				data := prefs.Get()
				for _, option := range data.Qualities {
					if option.Key == data.Quality {
						return option.Label
					}
				}
				return data.Quality
			}, func() { key := "quality"; dialog.Set(&key) })
			row("设备下载目录", func() string {
				if path := prefs.Get().Directory; path != "" {
					return path
				}
				return "系统下载目录 / Muses"
			}, func() { key := "directory"; dialog.Set(&key) })
		})
		ui.Dynamic(func() { chartMessage(status.Get()) })
	})
	ui.DialogFor(dialog, func(key *string, panel ui.Element) {
		data := prefs.Peek()
		title, options, selected := "保存位置", data.Targets, data.Target
		switch *key {
		case "quality":
			title, options, selected = "下载品质", data.Qualities, data.Quality
		case "directory":
			title = "设备下载目录"
			options = []downloadOption{{"pickDirectory", "选择目录"}}
			if data.Directory != "" {
				options = append(options, downloadOption{"directory", "恢复为系统下载目录"})
			}
		}
		panel.Label(title).Children(func() {
			ui.Text(title).Style(s.FontSize(18), s.FontWeight(s.Semibold))
			ui.List(options, func(option downloadOption) string { return option.Key }, func(option downloadOption, _ ui.ListRow) {
				ui.Button(option.Label).Style(flatControl(), s.Width(s.Fill), s.Height(40)).
					OnClick(func() {
						dialog.Set(nil)
						if *key == "directory" {
							save(option.Key, "")
						} else if option.Key != selected {
							save(*key, option.Key)
						}
					})
			}).RowHeight(40).Style(s.Width(s.Fill), s.Height(min(280, len(options)*40)))
		})
	})
}

func updateDownloadPreferences(ctx context.Context, action, value string, result *downloadPreferences) error {
	return call(ctx, downloadSettingsPath, map[string]string{"action": action, "value": value}, result)
}
