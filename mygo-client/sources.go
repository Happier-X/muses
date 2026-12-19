package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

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

func sourceEditorBody(content func()) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Direction(s.Vertical), s.Overflow(s.Scroll), s.Align(s.Center)).
		Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(640), s.Padding(12, 16, 16), s.Gap(10),
				s.Radius(16), s.Background(s.Palette.Surface)).Children(content)
		})
}

func (v *screen) visibleSources(router *ui.Router, localScan localMusicScan) {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	status := ui.NewSignal("")
	working := ui.NewSignal(false)
	revision := ui.NewSignal(0)
	adding := ui.NewSignal[*struct{}](nil)
	showLocalStatus := ui.NewSignal(false)
	selected := ui.NewSignal[*musicSource](nil)
	managed := ui.NewSignal[*musicSource](nil)
	removing := ui.NewSignal[*musicSource](nil)
	scanning := ui.NewSignal[*musicSource](nil)
	scanFailed := ui.NewSignal(false)
	scanStatus := ui.NewSignal("")
	busy := func() bool { return working.Get() || localScan.busy() }
	ui.Watch(v.sourceRemoval.Get, func(notice, _ string) {
		if notice == "" {
			return
		}
		showLocalStatus.Set(false)
		status.Set("")
		ui.Current().Toast(notice)
		revision.Set(revision.Get() + 1)
		v.sourceRemoval.Set("")
	})
	runScan := func(source *musicSource) {
		if busy() {
			return
		}
		showLocalStatus.Set(false)
		working.Set(true)
		scanFailed.Set(false)
		scanStatus.Set("")
		scanning.Set(source)
		path := "/sources/scan-local"
		if source.Type == "WEBDAV" {
			path = "/sources/webdav-scan"
		}
		go func() {
			result, err := requestLocalScan(ctx, path, map[string]string{"id": source.ID})
			if err == nil {
				select {
				case v.reload <- struct{}{}:
				default:
				}
			}
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					scanFailed.Set(true)
					scanStatus.Set(err.Error())
					working.Set(false)
					return
				}
				scanStatus.Set(result)
				working.Set(false)
			})
		}()
	}
	toolTopBar(router, "音源", nil, func() {
		ui.Button("添加音源").Style(flatControl()).Disabled(busy).OnClick(func() { adding.Set(&struct{}{}) })
		mediaButton(func() string { return "刷新音源" }, func() *ui.SVG { return refreshIcon }, 40, 22, busy,
			func() { revision.Set(revision.Get() + 1) })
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
	ui.DynamicOn(func() [2]int { return [2]int{revision.Get(), localScan.revision.Get()} }, func(_ [2]int) {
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
					if source.Type == "LOCAL" || source.Type == "WEBDAV" {
						ui.Button("⋯").Label("管理音源 " + source.Name).Style(flatControl()).Disabled(busy).
							OnClick(func() { managed.Set(&source) })
					}
				})
			}).RowHeight(70).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, 16))
		})
	})
	toolActionSheet(managed, "管理音源", func(source *musicSource, closeSheet func()) {
		ui.Text(source.Name).Style(s.FontSize(18), s.FontWeight(s.Semibold), s.MaxLines(2), s.Padding(8, 12))
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Background), s.Radius(12)).Children(func() {
			ui.Button("编辑").Style(songActionStyle()).Disabled(busy).OnClick(func() {
				closeSheet()
				if source.Type == "LOCAL" {
					selected.Set(source)
				} else {
					openWebDavEditor(router, source.ID)
				}
			})
			ui.Button("扫描").Style(songActionStyle()).Disabled(busy).OnClick(func() {
				closeSheet()
				runScan(source)
			})
			ui.Button("移除音源").Style(songActionStyle(), s.TextColor(s.Palette.Danger)).Disabled(busy).OnClick(func() {
				closeSheet()
				removing.Set(source)
			})
		})
	})
	ui.DynamicOn(scanning.Get, func(source *musicSource) {
		if source == nil {
			return
		}
		open := ui.NewSignal(true)
		ui.Watch(open.Get, func(visible, _ bool) {
			if visible {
				return
			}
			if working.Get() {
				open.Set(true)
			} else {
				scanning.Set(nil)
			}
		})
		ui.Dialog(open, func(panel ui.Element) {
			panel.Label("扫描音源").Style(s.Width(s.Fill), s.MaxWidth(440), s.Padding(24), s.Radius(24), s.Gap(12)).
				Children(func() {
					ui.Text(source.Name).Style(s.FontSize(18), s.FontWeight(s.Semibold), s.MaxLines(2))
					ui.DynamicOn(working.Get, func(active bool) {
						if active {
							sourceScanProgress(*source)
							return
						}
						title, color := "扫描完成", s.Palette.Text
						if scanFailed.Get() {
							title, color = "扫描失败", s.Palette.Danger
						}
						ui.Text(title).Style(s.FontWeight(s.Semibold), s.TextColor(color))
						ui.Text(scanStatus.Get()).Style(s.Width(s.Fill), s.MaxLines(5), s.TextColor(s.Palette.TextMuted))
						ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							buttonSize := s.Of(s.Width(0), s.Grow(1), s.Height(44))
							if scanFailed.Get() {
								ui.Button("关闭").Style(buttonSize).OnClick(func() { open.Set(false) })
								ui.PrimaryButton("重试扫描").Style(buttonSize).Disabled(busy).OnClick(func() { runScan(source) })
							} else {
								ui.PrimaryButton("完成").Style(buttonSize).OnClick(func() { open.Set(false) })
							}
						})
					})
				})
		})
	})
	ui.DialogFor(removing, func(source *musicSource, panel ui.Element) {
		panel.Label("确认移除音源").Children(func() {
			ui.Text("移除「"+source.Name+"」？").Style(s.FontSize(18), s.FontWeight(s.Semibold), s.MaxLines(2))
			ui.Text("该音源的曲目将从曲库和播放队列中移除，原始文件会保留。")
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("取消").OnClick(func() { removing.Set(nil) })
				ui.PrimaryButton("确认移除").Disabled(busy).OnClick(func() {
					showLocalStatus.Set(false)
					status.Set("")
					v.sourceRemoval.Set("")
					v.commandError.Set("")
					v.send(command{"/player/source-remove", map[string]string{"id": source.ID, "type": source.Type}})
					removing.Set(nil)
				})
			})
		})
	})
	toolActionSheet(adding, "添加音源", func(_ *struct{}, closeSheet func()) {
		ui.Text("添加音源").Style(s.FontSize(18), s.FontWeight(s.Semibold), s.Padding(8, 12))
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Background), s.Radius(12)).Children(func() {
			ui.Button("本地音源").Style(songActionStyle()).Disabled(busy).OnClick(func() {
				closeSheet()
				showLocalStatus.Set(true)
				localScan.start(true)
			})
			ui.Button("WebDAV 音源").Style(songActionStyle()).Disabled(busy).OnClick(func() {
				closeSheet()
				openWebDavEditor(router, "")
			})
			ui.Button("LX 音源").Style(songActionStyle()).Disabled(busy).OnClick(func() {
				closeSheet()
				openLxSourceEditor(router, "", false)
			})
		})
		ui.Button("取消").Style(songActionStyle()).OnClick(closeSheet)
	})
	ui.DialogFor(selected, func(source *musicSource, panel ui.Element) {
		editLocalSource(panel, *source, func(notice string) {
			selected.Set(nil)
			if notice != "" {
				showLocalStatus.Set(false)
				status.Set(notice)
				revision.Set(revision.Get() + 1)
			}
		})
	})
}

func editLocalSource(panel ui.Element, source musicSource, close func(string)) {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	view := ui.Current()
	name := ui.NewSignal(source.Name)
	path := ui.NewSignal(source.Path)
	busy := ui.NewSignal(false)
	status := ui.NewSignal("")
	run := func(timeout time.Duration, request func(context.Context) (string, error), done func(string)) {
		if busy.Get() {
			return
		}
		busy.Set(true)
		status.Set("")
		go func() {
			requestCtx, stop := context.WithTimeout(ctx, timeout)
			defer stop()
			result, err := request(requestCtx)
			view.Post(func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				if err != nil {
					status.Set(err.Error())
					return
				}
				done(result)
			})
		}()
	}
	panel.Label("编辑本地音源").Style(s.Width(s.Fill), s.MaxWidth(460), s.Padding(24), s.Radius(24), s.Gap(12)).Children(func() {
		ui.Text("编辑本地音源").Style(s.FontSize(20), s.FontWeight(s.Semibold))
		field := s.Of(s.Width(s.Fill), s.Height(44), s.Background(s.Palette.Background), s.BorderWidth(0), s.Radius(10))
		ui.Text("显示名称").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.TextInput(name).ReadOnly(busy.Get).Label("显示名称").Style(field)
		ui.Text("音乐目录").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.TextInput(path).ReadOnly(true).Label("音乐目录").Style(field)
		ui.Button("选择目录").Style(flatControl()).Disabled(busy.Get).OnClick(func() {
			run(10*time.Minute, pickLocalMusicDirectory, func(directory string) {
				if directory != "" {
					path.Set(directory)
				}
			})
		})
		ui.Dynamic(func() { chartMessage(status.Get()) })
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			buttonSize := s.Of(s.Width(0), s.Grow(1), s.Height(44))
			ui.Button("取消").Style(buttonSize).Disabled(busy.Get).OnClick(func() { close("") })
			ui.PrimaryButton("保存修改").Style(buttonSize).Disabled(func() bool {
				return busy.Get() || strings.TrimSpace(name.Get()) == "" || strings.TrimSpace(path.Get()) == ""
			}).OnClick(func() {
				args := map[string]string{"id": source.ID, "name": strings.TrimSpace(name.Get())}
				if directory := strings.TrimSpace(path.Get()); directory != source.Path {
					args["path"] = directory
				}
				run(20*time.Second, func(ctx context.Context) (string, error) {
					var result struct{ Message string }
					err := call(ctx, "/sources/edit-local", args, &result)
					return result.Message, err
				}, close)
			})
		})
	})
}

func sourceScanProgress(source musicSource) {
	type scanProgress struct {
		Current, Total int
		File           string
	}
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	view := ui.Current()
	progress := ui.NewSignal(scanProgress{})
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			request, stop := context.WithTimeout(ctx, 3*time.Second)
			var data scanProgress
			err := call(request, "/sources/scan-progress", map[string]string{"id": source.ID, "type": source.Type}, &data)
			stop()
			if err == nil && data != (scanProgress{}) {
				view.Post(func() {
					if ctx.Err() == nil {
						progress.Set(data)
					}
				})
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	ui.DynamicOn(func() bool { return progress.Get().Total > 0 }, func(known bool) {
		if known {
			ui.ProgressBar(func() float64 {
				data := progress.Get()
				return progressFraction(int64(data.Current), int64(data.Total))
			}).Style(s.Width(s.Fill))
		} else {
			ui.Spinner()
		}
	})
	ui.Text(func() string {
		data := progress.Get()
		if data.Total > 0 {
			return fmt.Sprintf("已处理 %d / %d", data.Current, data.Total)
		}
		if data.Current > 0 {
			return fmt.Sprintf("已找到 %d 首", data.Current)
		}
		return "正在枚举音乐目录…"
	})
	ui.Dynamic(func() {
		if file := progress.Get().File; file != "" {
			ui.Text(file).Style(s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
		}
	})
}
