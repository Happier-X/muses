package main

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type lxScript struct {
	ID, Name, Author, Version string
	Enabled, CanUpdate        bool
}

const (
	lxListPath     = "/sources/lx-list"
	lxBuiltinsPath = "/sources/lx-builtins"
)

type lxListing struct {
	BuiltinsEnabled bool
	Scripts         []lxScript
}

func loadLxSources(show func(lxListing)) {
	loadExplorePart(lxListPath, func(ctx context.Context, path string) (lxListing, error) {
		var result lxListing
		err := call(ctx, path, nil, &result)
		return result, err
	}, show)
}

func onlineSourcesScreen(router *ui.Router) {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	revision := ui.NewSignal(0)
	managing := ui.NewSignal[*lxScript](nil)
	deleting := ui.NewSignal[*lxScript](nil)
	working := ui.NewSignal(false)
	status := ui.NewSignal("")
	update := func(path string, body map[string]any) {
		if working.Get() {
			return
		}
		working.Set(true)
		status.Set("")
		go func() {
			request, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			var result struct{ Message string }
			err := call(request, path, body, &result)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				working.Set(false)
				if err != nil {
					status.Set(err.Error())
					return
				}
				status.Set(result.Message)
				revision.Set(revision.Get() + 1)
			})
		}()
	}
	toolTopBar(router, "在线音源", nil, func() {
		ui.Button("导入脚本").Style(flatControl()).Disabled(working.Get).OnClick(func() { openLxSourceEditor(router, "", false) })
	})
	ui.Dynamic(func() { chartMessage(status.Get()) })
	ui.DynamicOn(func() int {
		if router.Path() != "/online-sources" {
			return -1
		}
		return revision.Get()
	}, func(number int) {
		if number < 0 {
			return
		}
		refreshing := ui.NewSignal(false)
		refresh := func() { revision.Set(revision.Peek() + 1) }
		loadLxSources(func(data lxListing) {
			ui.Row().Style(s.Width(s.Fill), s.Height(52), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text("内置音源").Style(s.Grow(1), s.FontSize(16))
				lxToggle(data.BuiltinsEnabled, working.Get, func() {
					update(lxBuiltinsPath, map[string]any{"enabled": !data.BuiltinsEnabled})
				})
			})
			if len(data.Scripts) == 0 {
				refreshablePlaceholder(refreshing, refresh, func() string { return "暂无自定义在线音源" }, func() string { return "" })
				return
			}
			ui.List(data.Scripts, func(script lxScript) string { return script.ID }, func(script lxScript, _ ui.ListRow) {
				ui.Row().Style(s.Width(s.Fill), s.Height(64), s.Padding(8, 12), s.Align(s.Center), s.Gap(8),
					s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(3)).Children(func() {
						ui.Text(script.Name).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.SingleLine(true))
						if text := lxMetadata(script.Author, script.Version); text != "" {
							ui.Text(text).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						}
					})
					lxToggle(script.Enabled, working.Get, func() {
						update("/sources/lx-enabled", map[string]any{"id": script.ID, "enabled": !script.Enabled})
					})
					ui.Button("管理").Style(flatControl()).Disabled(working.Get).OnClick(func() { managing.Set(&script) })
				})
			}).RowHeight(70).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, 16)).PullToRefresh(refreshing, refresh)
		})
	})
	toolActionSheet(managing, "管理在线音源", func(script *lxScript, closeSheet func()) {
		ui.Text(script.Name).Style(s.FontSize(18), s.FontWeight(s.Semibold), s.MaxLines(2), s.Padding(8, 12))
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Background), s.Radius(12)).Children(func() {
			ui.Button("编辑音源").Style(songActionStyle()).OnClick(func() {
				closeSheet()
				openLxSourceEditor(router, script.ID, false)
			})
			if script.CanUpdate {
				ui.Button("检查更新").Style(songActionStyle()).OnClick(func() {
					closeSheet()
					openLxSourceEditor(router, script.ID, true)
				})
			} else {
				chartMessage("该脚本没有保存更新网址")
			}
			ui.Button("删除音源").Style(songActionStyle(), s.TextColor(s.Palette.Danger)).OnClick(func() {
				closeSheet()
				deleting.Set(script)
			})
		})
		ui.Button("关闭").Style(songActionStyle()).OnClick(closeSheet)
	})
	ui.DialogFor(deleting, func(script *lxScript, panel ui.Element) {
		panel.Label("确认删除在线音源").Children(func() {
			ui.Text("删除「"+script.Name+"」？").Style(s.FontSize(18), s.FontWeight(s.Semibold), s.MaxLines(2))
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("取消").OnClick(func() { deleting.Set(nil) })
				ui.PrimaryButton("确认删除").OnClick(func() {
					deleting.Set(nil)
					update("/sources/lx-delete", map[string]any{"id": script.ID})
				})
			})
		})
	})
}

func lxToggle(enabled bool, busy func() bool, onClick func()) {
	label, current := "启用", "已停用"
	if enabled {
		label, current = "停用", "已启用"
	}
	ui.Text(current).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	ui.Button(label).Style(flatControl()).Disabled(busy).OnClick(onClick)
}

func lxMetadata(author, version string) string {
	var values []string
	if author != "" {
		values = append(values, author)
	}
	if version != "" {
		values = append(values, version)
	}
	return strings.Join(values, " · ")
}

type lxValidation struct {
	Token, Name, Author, Version string
	Platforms                    []string
	Unchanged, Downloaded        bool
}

const maxLxScriptBytes = 2 * 1024 * 1024

func lxPlatformNames(platforms []string) string {
	names := map[string]string{"wy": "网易云音乐", "tx": "QQ 音乐", "kg": "酷狗音乐", "kw": "酷我音乐", "mg": "咪咕音乐", "local": "本地"}
	labels := make([]string, 0, len(platforms))
	for _, platform := range platforms {
		name := names[platform]
		if name == "" {
			name = platform
		}
		labels = append(labels, name)
	}
	return strings.Join(labels, "、")
}

func openLxSourceEditor(router *ui.Router, id string, update bool) {
	args := url.Values{}
	if id != "" {
		args.Set("id", id)
	}
	if update {
		args.Set("mode", "update")
	}
	path := "/sources/lx"
	if query := args.Encode(); query != "" {
		path += "?" + query
	}
	router.Push(path)
}

func lxSourceEditor(router *ui.Router, route *ui.Route) {
	type editorRoute struct {
		active, update bool
		id             string
	}
	view := ui.Current()
	ui.DynamicOn(func() editorRoute {
		if router.Path() != "/sources/lx" {
			return editorRoute{}
		}
		return editorRoute{true, route.Query("mode") == "update", route.Query("id")}
	}, func(editor editorRoute) {
		if !editor.active {
			return
		}
		title := "添加 LX 音源"
		if editor.update {
			title = "更新 LX 音源"
		} else if editor.id != "" {
			title = "编辑 LX 音源"
		}
		toolTopBar(router, title, nil, nil)
		close := func(notice string) {
			if notice != "" {
				view.Toast(notice)
			}
			router.Back()
		}
		if editor.id == "" {
			lxImportForm(lxScript{}, false, close)
			return
		}
		loadLxSources(func(data lxListing) {
			index := slices.IndexFunc(data.Scripts, func(script lxScript) bool { return script.ID == editor.id })
			if index < 0 {
				chartMessage("该在线音源已移除，请返回列表")
				return
			}
			script := data.Scripts[index]
			if editor.update && !script.CanUpdate {
				chartMessage("该脚本没有保存更新网址")
				return
			}
			lxImportForm(script, !editor.update, close)
		})
	})
}

func lxImportForm(target lxScript, editing bool, close func(string)) {
	confirmLabel := "确认导入"
	if editing {
		confirmLabel = "保存修改"
	} else if target.ID != "" {
		confirmLabel = "确认更新"
	}
	sourceEditorBody(func() {
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		script := ui.NewSignal("")
		sourceURL := ui.NewSignal("")
		displayName := ui.NewSignal(target.Name)
		type draft struct{ script, url string }
		validated := ui.NewSignal(draft{})
		validation := ui.NewSignalFunc(lxValidation{}, nil)
		working := ui.NewSignal(false)
		status := ui.NewSignal("")
		run := func(timeout time.Duration, pending string, request func(context.Context) (func(), error)) {
			if working.Get() {
				return
			}
			working.Set(true)
			status.Set(pending)
			go func() {
				requestContext, stop := context.WithTimeout(ctx, timeout)
				defer stop()
				complete, err := request(requestContext)
				mygo.RunOnMain(func() {
					if ctx.Err() != nil {
						return
					}
					working.Set(false)
					if err != nil {
						status.Set(err.Error())
						return
					}
					status.Set("")
					complete()
				})
			}()
		}
		current := func() draft { return draft{script.Get(), strings.TrimSpace(sourceURL.Get())} }
		isValidated := func() bool { return validation.Get().Token != "" && current() == validated.Get() }
		validate := func(path string, args map[string]string, timeout time.Duration, pending string) {
			input := current()
			validation.Set(lxValidation{})
			run(timeout, pending, func(ctx context.Context) (func(), error) {
				var data lxValidation
				err := call(ctx, path, args, &data)
				return func() {
					validated.Set(input)
					validation.Set(data)
					if !editing {
						displayName.Set(data.Name)
					}
				}, err
			})
		}
		if editing {
			ui.Text("音源名称")
			ui.TextInput(displayName).Placeholder("音源名称").ReadOnly(working.Get).Label("音源名称").Style(s.Width(s.Fill))
		} else if target.ID != "" {
			ui.Text(target.Name).Style(s.MaxLines(2))
			ui.Button("从原网址检查更新").Style(flatControl()).Disabled(working.Get).OnClick(func() {
				validate("/sources/lx-check-update", map[string]string{"id": target.ID}, 70*time.Second, "正在下载并校验脚本…")
			})
		} else {
			ui.Button("选择脚本文件").Style(flatControl()).Disabled(working.Get).OnClick(func() {
				run(10*time.Minute, "正在选择文件…", func(ctx context.Context) (func(), error) {
					source, err := pickLxScript(ctx)
					return func() {
						if source != "" {
							script.Set(source)
							validation.Set(lxValidation{})
						}
					}, err
				})
			})
			ui.TextArea(script).Placeholder("粘贴洛雪脚本内容").ReadOnly(working.Get).
				Label("洛雪脚本内容").Style(s.Width(s.Fill), s.Height(96), s.FontSize(13))
			ui.Button("校验脚本").Style(flatControl()).Disabled(func() bool { return working.Get() || strings.TrimSpace(script.Get()) == "" }).
				OnClick(func() {
					source := script.Get()
					if len(source) > maxLxScriptBytes {
						validation.Set(lxValidation{})
						status.Set("脚本超过 2 MiB")
						return
					}
					validate("/sources/lx-validate", map[string]string{"script": source}, 30*time.Second, "正在校验脚本…")
				})
		}
		if editing || target.ID == "" {
			placeholder := "输入脚本网址"
			if editing {
				placeholder = "新脚本网址，留空仅改名"
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.TextInput(sourceURL).Placeholder(placeholder).ReadOnly(working.Get).Label("脚本网址").
					Style(s.Grow(1), s.Width(0), s.Height(40))
				ui.Button("下载并校验").Style(flatControl()).Disabled(func() bool {
					return working.Get() || strings.TrimSpace(sourceURL.Get()) == ""
				}).OnClick(func() {
					args := map[string]string{"url": strings.TrimSpace(sourceURL.Get())}
					if editing {
						args["id"] = target.ID
					}
					validate("/sources/lx-validate-url", args,
						70*time.Second, "正在下载并校验脚本…")
				})
			})
		}
		ui.Dynamic(func() {
			if isValidated() {
				data := validation.Get()
				ui.Text(data.Name).Style(s.FontWeight(s.Semibold), s.MaxLines(2))
				if data.Unchanged {
					chartMessage("网址中的脚本与当前版本相同")
				} else if data.Downloaded {
					chartMessage("已校验从网址下载的脚本")
				}
				ui.Text("支持平台：" + lxPlatformNames(data.Platforms)).Style(s.MaxLines(2))
				if text := lxMetadata(data.Author, data.Version); text != "" {
					ui.Text(text).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
				if !editing {
					ui.TextInput(displayName).Placeholder("音源名称").ReadOnly(working.Get).Label("音源名称").Style(s.Width(s.Fill))
				}
			}
			chartMessage(status.Get())
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			ui.Button("取消").Disabled(working.Get).OnClick(func() { close("") })
			renameOnly := func() bool { return editing && strings.TrimSpace(sourceURL.Get()) == "" }
			ui.PrimaryButton(confirmLabel).Disabled(func() bool {
				return working.Get() || (editing && strings.TrimSpace(displayName.Get()) == "") || (!renameOnly() && !isValidated())
			}).OnClick(func() {
				path := "/sources/lx-import"
				args := map[string]string{"token": validation.Get().Token, "name": displayName.Get()}
				if renameOnly() {
					path = "/sources/lx-rename"
					args = map[string]string{"id": target.ID, "name": displayName.Get()}
				}
				run(15*time.Second, "正在保存音源…", func(ctx context.Context) (func(), error) {
					var result struct{ Message string }
					err := call(ctx, path, args, &result)
					return func() { close(result.Message) }, err
				})
			})
		})
	})
}
