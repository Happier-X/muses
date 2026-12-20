package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type localMusicScan struct {
	start      func(bool)
	busy       func() bool
	status     *ui.Signal[string]
	revision   *ui.Signal[int]
	refreshing *ui.Signal[bool]
}

func (v *screen) newLocalMusicScan() localMusicScan {
	ctx, stop := context.WithCancel(context.Background())
	ui.OnCleanup(stop)
	scanning := ui.NewSignal(false)
	refreshing := ui.NewSignal(false)
	status := ui.NewSignal("")
	revision := ui.NewSignal(0)
	busy := func() bool { return scanning.Get() || v.busy.Get() }
	start := func(pickFolder bool) {
		if busy() {
			if !scanning.Peek() {
				refreshing.Set(false)
			}
			return
		}
		scanning.Set(true)
		refreshing.Set(!pickFolder)
		if pickFolder {
			status.Set("选择音乐文件夹后将开始扫描…")
		} else {
			status.Set("正在准备扫描曲库…")
		}
		go func() {
			result, err := scanMusicLibrary(ctx, pickFolder, func() {
				mygo.RunOnMain(func() {
					if ctx.Err() == nil {
						if pickFolder {
							status.Set("正在扫描音乐文件夹…")
						} else {
							status.Set("正在扫描本地和 WebDAV 音源…")
						}
					}
				})
			})
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				scanning.Set(false)
				refreshing.Set(false)
				if err != nil {
					status.Set("无法完成扫描：" + err.Error())
					return
				}
				status.Set(result)
				if result == "" {
					return
				}
				revision.Set(revision.Get() + 1)
				select {
				case v.reload <- struct{}{}:
				default:
				}
			})
		}()
	}
	return localMusicScan{start: start, busy: busy, status: status, revision: revision, refreshing: refreshing}
}

func (scan localMusicScan) refresh() { scan.start(false) }

func (scan localMusicScan) bindRefresh(element ui.Element) {
	element.PullToRefresh(scan.refreshing, scan.refresh)
}

func (scan localMusicScan) controls() {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(0, 16), s.Gap(8)).Children(func() {
		ui.Button("添加音乐文件夹").Style(flatControl()).Disabled(scan.busy).OnClick(func() { scan.start(true) })
	})
	scan.showStatus()
}

func (scan localMusicScan) showStatus() {
	ui.Dynamic(func() {
		if text := scan.status.Get(); text != "" {
			ui.Column().Style(s.Width(s.Fill), s.Height(min(108, 20*(strings.Count(text, "\n")+1))),
				s.Overflow(s.Scroll), s.Padding(0, 16)).Children(func() {
				ui.Text(text).Style(s.Width(s.Fill), s.FontSize(13))
			})
		}
	})
}

func requestLocalScan(ctx context.Context, path string, body map[string]string) (string, error) {
	request, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	var result struct{ Message string }
	err := call(request, path, body, &result)
	return result.Message, err
}

type sourceScanResult struct {
	Message string
	Scanned int
	Added   int
	Missing int
	Skipped bool
}

func requestSourceScan(ctx context.Context, path string, body map[string]string) (sourceScanResult, error) {
	request, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	var result sourceScanResult
	err := call(request, path, body, &result)
	return result, err
}
