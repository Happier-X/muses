package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const appUpdatePath = "/settings/app-update"

type appUpdateInfo struct {
	Version, Tag, AssetName, Notes, ReleasePage string
}

func appUpdateSettings() {
	ui.Text("应用更新").Style(s.FontSize(15), s.FontWeight(s.Semibold))
	ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
		loadExplorePart(appUpdatePath, func(ctx context.Context, path string) (appUpdateInfo, error) {
			var info appUpdateInfo
			err := call(ctx, path, nil, &info)
			return info, err
		}, appUpdateForm)
	})
}

func appUpdateForm(initial appUpdateInfo) {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	busy := ui.NewSignal(false)
	info := ui.NewSignal(initial)
	status := ui.NewSignal("")
	check := func() {
		if busy.Get() {
			return
		}
		busy.Set(true)
		status.Set("正在检查更新…")
		go func() {
			request, stop := context.WithTimeout(ctx, 50*time.Second)
			defer stop()
			var result appUpdateInfo
			err := call(request, appUpdatePath, map[string]bool{"check": true}, &result)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				if err != nil {
					status.Set("检查更新失败，请稍后重试")
					return
				}
				info.Set(result)
				if result.Tag == "" {
					status.Set("已是最新版本")
				} else {
					status.Set("")
				}
			})
		}()
	}
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(46), s.Padding(0, 12), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text("当前版本 " + initial.Version).Style(s.Grow(1))
		ui.Button("检查更新").Style(flatControl()).Disabled(busy.Get).OnClick(check)
	})
	ui.Dynamic(func() { chartMessage(status.Get()) })
	ui.DynamicOn(info.Get, func(result appUpdateInfo) {
		if result.Tag == "" {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(8)).Children(func() {
			ui.Text("发现新版本 " + result.Tag).Style(s.FontWeight(s.Semibold))
			appUpdateDetails(result)
			ui.Button("打开发布页").Style(flatControl()).OnClick(func() {
				if err := mygo.Shell.OpenExternal(result.ReleasePage); err != nil {
					status.Set("无法打开发布页")
				}
			})
		})
	})
}

func appUpdateDetails(info appUpdateInfo) {
	ui.Text(info.AssetName).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	if info.Notes != "" {
		ui.Text(info.Notes).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.MaxLines(8))
	}
}

func (v *screen) checkStartupUpdate(ctx context.Context) {
	request, stop := context.WithTimeout(ctx, 50*time.Second)
	defer stop()
	var info appUpdateInfo
	if err := call(request, appUpdatePath, map[string]bool{"check": true, "startup": true}, &info); err != nil || info.Tag == "" {
		return
	}
	mygo.RunOnMain(func() {
		if ctx.Err() == nil {
			v.startupUpdate.Set(&info)
		}
	})
}

func startupUpdateDialog(update *ui.Signal[*appUpdateInfo]) {
	ui.DialogFor(update, func(info *appUpdateInfo, panel ui.Element) {
		title := "发现新版本 " + info.Tag
		panel.Label(title).Children(func() {
			status := ui.NewSignal("")
			ui.Text(title).Style(s.FontSize(18), s.FontWeight(s.Semibold))
			appUpdateDetails(*info)
			ui.Dynamic(func() { chartMessage(status.Get()) })
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("稍后").OnClick(func() { update.Set(nil) })
				ui.PrimaryButton("打开发布页").OnClick(func() {
					if err := mygo.Shell.OpenExternal(info.ReleasePage); err != nil {
						status.Set("无法打开发布页")
						return
					}
					update.Set(nil)
				})
			})
		})
	})
}
