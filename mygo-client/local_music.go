package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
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
	result, err := requestLocalScanResult(ctx, path, body)
	return result.Message, err
}

func requestLocalScanResult(ctx context.Context, path string, body map[string]string) (sourceScanResult, error) {
	request, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	var result sourceScanResult
	err := call(request, path, body, &result)
	return result.normalized(body["name"]), err
}

type sourceScanResult struct {
	Message string
	Scanned int
	Added   int
	Missing int
	Skipped bool
}

func (result sourceScanResult) normalized(source string) sourceScanResult {
	if result.Scanned < 0 { result.Scanned = 0 }
	if result.Added < 0 { result.Added = 0 }
	if result.Missing < 0 { result.Missing = 0 }
	if result.Added > result.Scanned { result.Added = result.Scanned }
	if result.Missing > result.Scanned { result.Missing = result.Scanned }
	if result.Message == "" {
		switch {
		case result.Skipped:
			result.Message = fmt.Sprintf("%s · 扫描结果异常，已保留原有歌曲", source)
		case result.Scanned == 0:
			result.Message = fmt.Sprintf("%s · 未发现支持的音频文件", source)
		default:
			result.Message = fmt.Sprintf("%s · 找到 %d 首，新增 %d 首", source, result.Scanned, result.Added)
			if result.Missing > 0 { result.Message += fmt.Sprintf("，%d 首未找到", result.Missing) }
		}
	}
	return result
}

func requestSourceScan(ctx context.Context, path string, body map[string]string) (sourceScanResult, error) {
	request, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	if path == "/sources/scan-local" {
		result, err := scanLocalSource(request, body)
		return result.normalized(body["name"]), err
	}
	var result sourceScanResult
	err := call(request, path, body, &result)
	return result.normalized(body["name"]), err
}

type scanProgress struct {
	Current, Total int
	File           string
}

func (progress scanProgress) normalized() scanProgress {
	if progress.Current < 0 { progress.Current = 0 }
	if progress.Total < 0 { progress.Total = 0 }
	if progress.Total > 0 && progress.Current > progress.Total { progress.Current = progress.Total }
	return progress
}

func remoteScanProgress(ctx context.Context, source musicSource, out *scanProgress) error {
	return call(ctx, "/sources/scan-progress", map[string]string{"id": source.ID, "type": source.Type}, out)
}

func refreshMusicSources(ctx context.Context) (string, error) {
	request, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	sources, err := loadLibrarySources(request)
	if err != nil {
		return "", err
	}
	permission := sync.OnceValue(func() error { return allowLocalScan(request) })
	return scanSources(request, sources, func(source musicSource) (string, error) {
		body := map[string]string{"id": source.ID, "batch": "true"}
		if source.Type == "LOCAL" {
			if err := permission(); err != nil {
				return "", err
			}
			result, err := scanLocalSource(request, body)
			result = result.normalized(source.Name)
			return result.Message, err
		}
		result, err := requestLocalScanResult(request, "/sources/webdav-scan", body)
		return result.Message, err
	})
}

func scanSources(ctx context.Context, sources []musicSource, scan func(musicSource) (string, error)) (string, error) {
	var lines []string
	for _, source := range sources {
		if source.Type != "LOCAL" && source.Type != "WEBDAV" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		line, err := scan(source)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil {
			line = fmt.Sprintf("%s · 扫描失败：%v", source.Name, err)
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return "暂无可扫描的音源", nil
	}
	return strings.Join(lines, "\n"), nil
}
