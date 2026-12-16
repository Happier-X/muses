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
		if pickFolder {
			status.Set("选择音乐文件夹后将开始扫描…")
		} else {
			status.Set("正在准备扫描音乐文件夹…")
		}
		go func() {
			result, err := scanLocalMusic(ctx, pickFolder, func() {
				mygo.RunOnMain(func() {
					if ctx.Err() == nil {
						status.Set("正在扫描音乐文件夹…")
					}
				})
			})
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				scanning.Set(false)
				if err != nil {
					status.Set("无法完成扫描：" + err.Error())
					return
				}
				status.Set(result)
				if result == "" {
					return
				}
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

func requestLocalScan(ctx context.Context, path string, body map[string]string) (string, error) {
	request, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	var result struct{ Message string }
	err := call(request, path, body, &result)
	return result.Message, err
}
