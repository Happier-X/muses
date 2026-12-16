package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (v *screen) localMusicControls() func() {
	ctx, stop := context.WithCancel(context.Background())
	ui.OnCleanup(stop)
	scanning := ui.NewSignal(false)
	status := ui.NewSignal("")
	start := func(pickFolder bool) {
		if scanning.Get() {
			return
		}
		scanning.Set(true)
		status.Set("")
		go func() {
			path, body := "/library/scan-local", map[string]string{}
			if pickFolder {
				dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "选择音乐文件夹", Directory: true})
				if err != nil || len(dirs) == 0 {
					mygo.RunOnMain(func() {
						if ctx.Err() == nil {
							scanning.Set(false)
							status.Set(message(err))
						}
					})
					return
				}
				path, body = "/library/import-local", map[string]string{"path": dirs[0]}
			}
			if ctx.Err() != nil {
				return
			}
			mygo.RunOnMain(func() {
				if ctx.Err() == nil {
					status.Set("正在扫描音乐文件夹…")
				}
			})
			var result struct{ Message string }
			request, cancel := context.WithTimeout(ctx, 30*time.Minute)
			defer cancel()
			err := call(request, path, body, &result)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				scanning.Set(false)
				if err != nil {
					status.Set("无法完成扫描：" + err.Error())
					return
				}
				status.Set(result.Message)
				select {
				case v.reload <- struct{}{}:
				default:
				}
			})
		}()
	}
	return func() {
		unavailable := func() bool { return scanning.Get() || v.busy.Get() }
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(0, 16), s.Gap(8)).Children(func() {
			ui.Button("添加音乐文件夹").Style(flatControl()).Disabled(unavailable).OnClick(func() { start(true) })
			ui.Button("扫描本地音乐").Style(flatControl()).Disabled(unavailable).OnClick(func() { start(false) })
		})
		ui.Dynamic(func() {
			if text := status.Get(); text != "" {
				ui.Text(text).Style(s.Width(s.Fill), s.Padding(0, 16), s.FontSize(13), s.MaxLines(5))
			}
		})
	}
}
