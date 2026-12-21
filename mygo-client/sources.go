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
		return "本地"
	case "WEBDAV":
		return "WebDav"
	case "ONLINE":
		return "LX"
	default:
		return source.Type
	}
}

func (v *screen) sourcesScreen(router *ui.Router, localScan localMusicScan, scroll *ui.ScrollState) {
	ui.DynamicOn(func() bool { return router.Path() == "/sources" }, func(visible bool) {
		if visible {
			v.visibleSources(router, localScan, scroll)
		}
	})
}

func sourceEditorBody(scroll *ui.ScrollState, content func()) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Direction(s.Vertical), s.Overflow(s.Scroll), s.Align(s.Center)).
		TrackScroll(scroll).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(640), s.Padding(12, 16, 16), s.Gap(10),
			s.Radius(16), s.Background(s.Palette.Surface)).Children(content)
	})
}

func (v *screen) visibleSources(router *ui.Router, localScan localMusicScan, scroll *ui.ScrollState) {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	status := ui.NewSignal("")
	working := ui.NewSignal(false)
	revision := ui.NewSignal(0)
	refreshing := ui.NewSignal(false)
	loaded := ui.NewSignal(false)
	loadError := ui.NewSignal("")
	sources := ui.NewSignalFunc([]musicSource(nil), nil)
	adding := ui.NewSignal[*struct{}](nil)
	showLocalStatus := ui.NewSignal(false)
	selected := ui.NewSignal[*musicSource](nil)
	managed := ui.NewSignal[*musicSource](nil)
	removing := ui.NewSignal[*musicSource](nil)
	scanning := ui.NewSignal[*musicSource](nil)
	scanFailed := ui.NewSignal(false)
	scanStatus := ui.NewSignal("")
	scanResult := ui.NewSignal(sourceScanResult{})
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
	refresh := func() {
		refreshing.Set(true)
		revision.Set(revision.Get() + 1)
	}
	runScan := func(source *musicSource) {
		if busy() {
			return
		}
		showLocalStatus.Set(false)
		working.Set(true)
		scanFailed.Set(false)
		scanResult.Set(sourceScanResult{})
		scanStatus.Set("")
		scanning.Set(source)
		path := "/sources/scan-local"
		if source.Type == "WEBDAV" {
			path = "/sources/webdav-scan"
		}
		go func() {
			result, err := requestSourceScan(ctx, path, map[string]string{"id": source.ID})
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
				scanResult.Set(result)
				scanStatus.Set(result.Message)
				working.Set(false)
			})
		}()
	}
	toolTopBar(router, "音源", nil, func() {
		mediaButton(func() string { return "管理在线音源脚本" }, func() *ui.SVG { return moreIcon }, 40, 20, busy,
			func() { router.Push("/online-sources") })
		mediaButton(func() string { return "添加音源" }, func() *ui.SVG { return addIcon }, 40, 22, busy,
			func() { adding.Set(&struct{}{}) })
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
	type sourcesRequest struct{ revision, scan int }
	type sourcesResult struct {
		sources []musicSource
		err     string
	}
	result := ui.NewAsync(func() sourcesRequest {
		return sourcesRequest{revision.Get(), localScan.revision.Get()}
	}, func(ctx context.Context, _ sourcesRequest) (sourcesResult, error) {
		request, stop := context.WithTimeout(ctx, 12*time.Second)
		defer stop()
		var out sourcesResult
		var local struct{ Sources []musicSource }
		localErr := call(request, "/sources/list", nil, &local)
		if localErr == nil {
			out.sources = append(out.sources, slices.DeleteFunc(local.Sources, func(source musicSource) bool {
				return source.Type == "ONLINE"
			})...)
		}
		var lx lxListing
		lxErr := call(request, lxListPath, nil, &lx)
		if lxErr == nil {
			for _, script := range lx.Scripts {
				out.sources = append(out.sources, musicSource{ID: script.ID, Name: script.Name, Type: "ONLINE"})
			}
		}
		switch {
		case localErr != nil:
			out.err = message(localErr)
		case lxErr != nil:
			out.err = message(lxErr)
		}
		return out, nil
	})
	ui.WatchFunc(result.Get, func(value, _ sourcesResult) {
		loaded.Set(true)
		refreshing.Set(false)
		loadError.Set(value.err)
		if value.err == "" || len(value.sources) > 0 {
			sources.Set(value.sources)
		}
	}, nil)
	ui.Dynamic(func() { chartMessage(loadError.Get()) })
	ui.DynamicOn(func() bool { return len(sources.Get()) > 0 }, func(hasSources bool) {
		if !hasSources {
			refreshablePlaceholder(refreshing, refresh, func() string {
				if !loaded.Get() {
					return "正在加载…"
				}
				return "空空如也~"
			}, loadError.Get)
			return
		}
		list := ui.List(sources, func(source musicSource) string { return source.ID }, func(source musicSource, _ ui.ListRow) {
			ui.Row().Style(s.Width(s.Fill), s.Height(64), s.Padding(8, 12), s.Gap(6), s.Align(s.Center),
				s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(3)).Children(func() {
					ui.Text(source.Name).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.SingleLine(true))
					ui.Text(source.subtitle()).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
				ui.Button("⋯").Label("管理音源 " + source.Name).Style(flatControl()).Disabled(busy).
					OnClick(func() { managed.Set(&source) })
			})
		}).RowHeight(70).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, 16))
		list.TrackScroll(scroll)
		list.PullToRefresh(refreshing, refresh)
	})
	toolActionSheet(managed, "管理音源", func(source *musicSource, closeSheet func()) {
		ui.Text(source.Name).Style(s.FontSize(18), s.FontWeight(s.Semibold), s.MaxLines(2), s.Padding(8, 12))
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Background), s.Radius(12)).Children(func() {
			ui.Button("编辑").Style(songActionStyle()).Disabled(busy).OnClick(func() {
				closeSheet()
				switch source.Type {
				case "LOCAL":
					selected.Set(source)
				case "ONLINE":
					openLxSourceEditor(router, source.ID)
				default:
					openWebDavEditor(router, source.ID)
				}
			})
			ui.Button("删除").Style(songActionStyle(), s.TextColor(s.Palette.Danger)).Disabled(busy).OnClick(func() {
				closeSheet()
				removing.Set(source)
			})
			if source.Type != "ONLINE" {
				ui.Button("扫描").Style(songActionStyle()).Disabled(busy).OnClick(func() {
					closeSheet()
					runScan(source)
				})
			}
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
			panel.Label("扫描").Style(s.Width(s.Fill), s.MaxWidth(440), s.Padding(24), s.Radius(24), s.Gap(12)).
				Children(func() {
					ui.Text("扫描").Style(s.FontSize(20), s.FontWeight(s.Semibold))
					ui.Dynamic(func() {
						if working.Get() {
							sourceScanProgress(*source)
							return
						}
						if scanFailed.Get() {
							ui.Text("扫描失败").Style(s.FontWeight(s.Semibold), s.TextColor(s.Palette.Danger))
							ui.Text(scanStatus.Get()).Style(s.Width(s.Fill), s.MaxLines(5), s.TextColor(s.Palette.Danger))
							sourceScanStats(0, 1, 0)
							return
						}
						result := scanResult.Get()
						success, skipped := result.Scanned, 0
						if result.Skipped {
							success, skipped = 0, result.Scanned
						}
						sourceScanStats(success, 0, skipped)
						if result.Skipped || result.Missing > 0 {
							ui.Text(sourceScanResultText(result)).Style(s.Width(s.Fill), s.FontSize(13),
								s.TextColor(s.Palette.TextMuted))
						}
					})
				})
		})
	})
	ui.DialogFor(removing, func(source *musicSource, panel ui.Element) {
		panel.Label("删除").Children(func() {
			ui.Text("确定删除「"+source.Name+"」吗？").Style(s.FontSize(18), s.FontWeight(s.Semibold), s.MaxLines(2))
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("取消").OnClick(func() { removing.Set(nil) })
				ui.PrimaryButton("确定").Disabled(busy).OnClick(func() {
					showLocalStatus.Set(false)
					status.Set("")
					v.sourceRemoval.Set("")
					v.commandError.Set("")
					removing.Set(nil)
					v.send(command{path: "/player/source-remove", body: map[string]string{"id": source.ID, "type": source.Type}})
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
			ui.Button("WebDav 音源").Style(songActionStyle()).Disabled(busy).OnClick(func() {
				closeSheet()
				openWebDavEditor(router, "")
			})
			ui.Button("LX 音源").Style(songActionStyle()).Disabled(busy).OnClick(func() {
				closeSheet()
				openLxSourceEditor(router, "")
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
	panel.Label("编辑音源").Style(s.Width(s.Fill), s.MaxWidth(460), s.Padding(24), s.Radius(24), s.Gap(12)).Children(func() {
		ui.Text("编辑音源").Style(s.FontSize(20), s.FontWeight(s.Semibold))
		field := s.Of(s.Width(s.Fill), s.Height(44), s.Background(s.Palette.Background), s.BorderWidth(0), s.Radius(10))
		ui.Text("显示名称").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.TextInput(name).ReadOnly(busy.Get).Label("显示名称").Style(field)
		ui.Text("目录").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.TextInput(path).ReadOnly(busy.Get).Label("目录").Style(field)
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

func sourceScanStats(success, failed, skipped int) {
	stat := func(value int, label string, color s.Color) {
		ui.Column().Style(s.Width(0), s.Grow(1), s.Padding(0, 10), s.Align(s.Center), s.Gap(4)).Children(func() {
			ui.Text(fmt.Sprint(value)).Style(s.FontSize(20), s.FontWeight(s.Semibold), s.TextColor(color))
			ui.Text(label).Style(s.FontSize(13), s.TextColor(color))
		})
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		stat(success, "成功", s.Palette.Accent)
		stat(failed, "失败", s.Palette.Danger)
		stat(skipped, "跳过", s.Palette.TextMuted)
	})
}

func sourceScanResultText(result sourceScanResult) string {
	switch {
	case result.Skipped && result.Scanned == 0:
		return "本次未发现任何文件，已保留原有曲库。"
	case result.Skipped:
		return fmt.Sprintf("本次仅发现 %d 首，疑似音源异常，已保留原有曲库。", result.Scanned)
	default:
		extras := make([]string, 0, 2)
		if result.Added > 0 {
			extras = append(extras, fmt.Sprintf("新增 %d 首", result.Added))
		}
		if result.Missing > 0 {
			extras = append(extras, fmt.Sprintf("%d 首未找到已保留", result.Missing))
		}
		if len(extras) == 0 {
			return fmt.Sprintf("扫描完成：共 %d 首。", result.Scanned)
		}
		return fmt.Sprintf("扫描完成：共 %d 首（%s）。", result.Scanned, strings.Join(extras, "，"))
	}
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
	ui.ProgressBar(func() float64 {
		data := progress.Get()
		if data.Total > 0 {
			return progressFraction(int64(data.Current), int64(data.Total))
		}
		return -1
	}).Style(s.Width(s.Fill))
	ui.Dynamic(func() {
		data := progress.Get()
		if data.Total > 0 {
			ui.Text(fmt.Sprintf("已处理 %d / %d", data.Current, data.Total)).Style(s.Width(s.Fill), s.TextAlign(s.End),
				s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		}
	})
}
