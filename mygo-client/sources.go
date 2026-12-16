package main

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type musicSource struct {
	ID, Name, Type, Path string
}

func (source musicSource) subtitle() string {
	switch source.Type {
	case "LOCAL":
		return source.Path
	case "WEBDAV":
		return "WebDAV 音源"
	case "ONLINE":
		return "在线音源"
	default:
		return source.Type
	}
}

func (v *screen) sourcesScreen(router *ui.Router, localScan localMusicScan) {
	ui.DynamicOn(func() bool { return router.Path() == "/sources" }, func(visible bool) {
		if visible {
			v.visibleSources(router, localScan)
		}
	})
}

func (v *screen) visibleSources(router *ui.Router, localScan localMusicScan) {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	status := ui.NewSignal("")
	working := ui.NewSignal(false)
	revision := ui.NewSignal(0)
	adding := ui.NewSignal[*struct{}](nil)
	importing := ui.NewSignal[*lxScript](nil)
	showLocalStatus := ui.NewSignal(false)
	selected := ui.NewSignal[*musicSource](nil)
	webDav := ui.NewSignal[*musicSource](nil)
	busy := func() bool { return working.Get() || localScan.busy() }
	run := func(path string, args map[string]string, scan bool) {
		if busy() {
			return
		}
		showLocalStatus.Set(false)
		working.Set(true)
		if scan {
			status.Set("正在扫描音源…")
		} else {
			status.Set("正在保存音源名称…")
		}
		go func() {
			result, err := requestLocalScan(ctx, path, args)
			if scan && err == nil {
				select {
				case v.reload <- struct{}{}:
				default:
				}
			}
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				working.Set(false)
				if err != nil {
					status.Set(err.Error())
					return
				}
				status.Set(result)
				if !scan {
					revision.Set(revision.Get() + 1)
				}
			})
		}()
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Button("返回曲库").Style(flatControl()).OnClick(router.Back)
		ui.Text("音源").Style(s.Grow(1), s.FontSize(18), s.FontWeight(s.Semibold))
		ui.Button("添加音源").Style(flatControl()).Disabled(busy).OnClick(func() { adding.Set(&struct{}{}) })
		ui.Button("刷新").Style(flatControl()).Disabled(busy).OnClick(func() { revision.Set(revision.Get() + 1) })
	})
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, 16)).Children(func() {
		ui.Button("在线音源").Style(flatControl()).Disabled(busy).OnClick(func() { router.Push("/online-sources") })
	})
	ui.Dynamic(func() {
		text := status.Get()
		if showLocalStatus.Get() {
			text = localScan.status.Get()
		}
		if text != "" {
			ui.Text(text).Style(s.Width(s.Fill), s.Padding(0, 16), s.FontSize(13), s.MaxLines(5))
		}
	})
	ui.DynamicOn(func() [2]int { return [2]int{revision.Get(), localScan.imports.Get()} }, func(_ [2]int) {
		loadPart("/sources/list", func(ctx context.Context, path string) ([]musicSource, error) {
			var response struct{ Sources []musicSource }
			err := call(ctx, path, nil, &response)
			return slices.DeleteFunc(response.Sources, func(source musicSource) bool { return source.Type == "ONLINE" }), err
		}, func(sources []musicSource) {
			if len(sources) == 0 {
				ui.Text("暂无音源").Style(s.Padding(0, 16), s.TextColor(s.Palette.TextMuted))
				return
			}
			ui.List(sources, func(source musicSource) string { return source.ID }, func(source musicSource, _ ui.ListRow) {
				ui.Row().Style(s.Width(s.Fill), s.Height(64), s.Padding(8, 12), s.Gap(6), s.Align(s.Center),
					s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(3)).Children(func() {
						ui.Text(source.Name).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.SingleLine(true))
						ui.Text(source.subtitle()).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					})
					if source.Type == "LOCAL" {
						ui.Button("改名").Style(flatControl()).Disabled(busy).OnClick(func() { selected.Set(&source) })
						ui.Button("扫描").Style(flatControl()).Disabled(busy).OnClick(func() {
							run("/sources/scan-local", map[string]string{"id": source.ID}, true)
						})
					}
					if source.Type == "WEBDAV" {
						ui.Button("编辑").Style(flatControl()).Disabled(busy).OnClick(func() { webDav.Set(&source) })
						ui.Button("扫描").Style(flatControl()).Disabled(busy).OnClick(func() {
							run("/sources/webdav-scan", map[string]string{"id": source.ID}, true)
						})
					}
				})
			}).RowHeight(70).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, 16))
		})
	})
	ui.DialogFor(adding, func(_ *struct{}, panel ui.Element) {
		panel.Label("添加音源").Children(func() {
			ui.Text("添加音源").Style(s.FontSize(18), s.FontWeight(s.Semibold))
			ui.Button("本地音源").Style(flatControl()).Disabled(busy).OnClick(func() {
				adding.Set(nil)
				showLocalStatus.Set(true)
				localScan.start(true)
			})
			ui.Button("WebDAV 音源").Style(flatControl()).Disabled(busy).OnClick(func() {
				adding.Set(nil)
				webDav.Set(&musicSource{})
			})
			ui.Button("LX 音源").Style(flatControl()).Disabled(busy).OnClick(func() {
				adding.Set(nil)
				importing.Set(&lxScript{})
			})
			ui.Button("取消").OnClick(func() { adding.Set(nil) })
		})
	})
	ui.DialogFor(importing, func(script *lxScript, panel ui.Element) {
		lxImportDialog(panel, *script, func(message string) {
			importing.Set(nil)
			if message != "" {
				showLocalStatus.Set(false)
				status.Set(message)
			}
		})
	})
	ui.DialogFor(webDav, func(source *musicSource, panel ui.Element) {
		webDavEditor(panel, source.ID, func(message string) {
			webDav.Set(nil)
			if message != "" {
				showLocalStatus.Set(false)
				status.Set(message)
				revision.Set(revision.Get() + 1)
			}
		})
	})
	ui.DialogFor(selected, func(source *musicSource, panel ui.Element) {
		name := ui.NewSignal(source.Name)
		panel.Label("修改音源名称").Children(func() {
			ui.Text("修改音源名称").Style(s.FontSize(18), s.FontWeight(s.Semibold))
			ui.TextInput(name).Label("音源名称").Style(s.Width(s.Fill))
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("取消").OnClick(func() { selected.Set(nil) })
				ui.PrimaryButton("保存").Disabled(func() bool { return busy() || strings.TrimSpace(name.Get()) == "" }).OnClick(func() {
					run("/sources/rename-local", map[string]string{"id": source.ID, "name": name.Get()}, false)
					selected.Set(nil)
				})
			})
		})
	})
}
