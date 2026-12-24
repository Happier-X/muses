package main

import (
	"context"
	"encoding/json"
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

func downloadQualityLabel(key string) string {
	switch key {
	case "flac":
		return "无损"
	case "flac24bit":
		return "24bit"
	case "hires":
		return "Hi-Res"
	case "atmos":
		return "全景声"
	case "atmos_plus":
		return "全景声+"
	case "master":
		return "母带"
	}
	return key
}

func (prefs *downloadPreferences) UnmarshalJSON(data []byte) error {
	type fields downloadPreferences
	var raw struct {
		fields
		QualityKeys []string
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*prefs = downloadPreferences(raw.fields)
	if raw.QualityKeys != nil {
		prefs.Qualities = make([]downloadOption, 0, len(raw.QualityKeys))
		for _, key := range raw.QualityKeys {
			prefs.Qualities = append(prefs.Qualities, downloadOption{key, downloadQualityLabel(key)})
		}
	}
	return nil
}

func downloadSongAction(router *ui.Router, id string, onQueued func()) {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	view := ui.Current()
	busy := ui.NewSignal(false)
	ui.Button("添加到下载队列").Style(songActionStyle()).Disabled(busy.Get).OnClick(func() {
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

func downloadPreferencesRows() {
	loadExplorePart(downloadSettingsPath, readDownloadPreferences, downloadPreferencesForm)
}

func downloadPreferencesForm(initial downloadPreferences) {
	prefs := ui.NewSignalFunc(initial, nil)
	busy := ui.NewSignal(false)
	status := ui.NewSignal("")
	targetDialog := ui.NewSignal[*struct{}](nil)
	qualityDialog := ui.NewSignal[*struct{}](nil)
	directoryDialog := ui.NewSignal[*struct{}](nil)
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
		ui.Button("").Label(title).Style(s.Width(s.Fill), s.MinHeight(52), s.Padding(16), s.Radius(0),
			s.Background(s.Transparent), s.BorderWidth(0), s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.Pressed(s.Background(s.Palette.SurfacePressed)), pressMotion).Disabled(busy.Get).OnClick(action).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(3)).Children(func() {
					ui.Text(title).Style(s.FontSize(16))
					ui.Text(value).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
				})
				ui.Icon(chevronRightIcon).Style(s.FontSize(16), s.Shrink(0), s.TextColor(s.Palette.TextMuted))
			})
		})
	}
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		row("保存位置", func() string { return prefs.Get().TargetLabel }, func() { targetDialog.Set(&struct{}{}) })
		row("下载品质", func() string {
			data := prefs.Get()
			for _, option := range data.Qualities {
				if option.Key == data.Quality {
					return option.Label
				}
			}
			return data.Quality
		}, func() { qualityDialog.Set(&struct{}{}) })
		row("设备下载目录", func() string {
			if path := prefs.Get().Directory; path != "" {
				return path
			}
			return "系统下载目录 / Muses"
		}, func() { directoryDialog.Set(&struct{}{}) })
	})
	ui.Dynamic(func() { chartMessage(status.Get()) })
	toolActionSheet(targetDialog, "保存位置", func(_ *struct{}, closeSheet func()) {
		for _, option := range prefs.Peek().Targets {
			option := option
			ui.Button(option.Label).Style(songActionStyle()).OnClick(func() {
				closeSheet()
				if option.Key != prefs.Peek().Target {
					save("target", option.Key)
				}
			})
		}
	})
	toolActionSheet(qualityDialog, "下载品质", func(_ *struct{}, closeSheet func()) {
		for _, option := range prefs.Peek().Qualities {
			option := option
			ui.Button(option.Label).Style(songActionStyle()).OnClick(func() {
				closeSheet()
				if option.Key != prefs.Peek().Quality {
					save("quality", option.Key)
				}
			})
		}
	})
	toolActionSheet(directoryDialog, "设备下载目录", func(_ *struct{}, closeSheet func()) {
		ui.Button("选择目录").Style(songActionStyle()).OnClick(func() {
			closeSheet()
			save("pickDirectory", "")
		})
		if prefs.Peek().Directory != "" {
			ui.Button("恢复为系统下载目录").Style(songActionStyle()).OnClick(func() {
				closeSheet()
				save("directory", "")
			})
		}
	})
}

func updateDownloadPreferences(ctx context.Context, action, value string, result *downloadPreferences) error {
	if err := call(ctx, downloadSettingsPath, map[string]string{"action": action, "value": value}, &struct{}{}); err != nil {
		return err
	}
	prefs, err := readDownloadPreferences(ctx, downloadSettingsPath)
	if err == nil {
		*result = prefs
	}
	return err
}
