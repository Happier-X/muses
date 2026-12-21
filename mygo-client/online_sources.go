package main

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type lxScript struct {
	ID, Name, Author, Version, Description, LoadError string
	Enabled                                           bool
	Platforms                                         []string
}

type lxFileImport struct {
	Content string
}

type lxUrlImport struct{}

const (
	lxListPath     = "/sources/lx-list"
	lxBuiltinsPath = "/sources/lx-builtins"
)

type lxListing struct{ Scripts []lxScript }

func onlineSourcesScreen(router *ui.Router, scroll *ui.ScrollState) {
	ui.DynamicOn(func() bool { return router.Path() == "/online-sources" }, func(visible bool) {
		if visible {
			visibleOnlineSources(router, scroll)
		}
	})
}

func visibleOnlineSources(router *ui.Router, scroll *ui.ScrollState) {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	view := ui.Current()
	revision := ui.NewSignal(0)
	managing := ui.NewSignal[*lxScript](nil)
	deleting := ui.NewSignal[*lxScript](nil)
	importOptions := ui.NewSignal[*struct{}](nil)
	fileImport := ui.NewSignal[*lxFileImport](nil)
	urlImport := ui.NewSignal[*lxUrlImport](nil)
	working := ui.NewSignal(false)
	update := func(path string, body map[string]any) {
		if working.Get() {
			return
		}
		working.Set(true)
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
					view.Toast(err.Error())
					revision.Set(revision.Get() + 1)
					return
				}
				if result.Message != "" {
					view.Toast(result.Message)
				}
				revision.Set(revision.Get() + 1)
			})
		}()
	}
	toolTopBar(router, "在线音源脚本", nil, func() {
		mediaButton(func() string { return "导入脚本" }, func() *ui.SVG { return addIcon }, 40, 22, working.Get, func() {
			importOptions.Set(&struct{}{})
		})
	})
	refreshing := ui.NewSignal(false)
	scripts := loadExploreSection(revision.Get, "在线音源脚本加载失败，请重试", func(ctx context.Context, _ bool) ([]lxScript, string, error) {
		var listing lxListing
		err := call(ctx, lxListPath, nil, &listing)
		return listing.Scripts, "", err
	})
	ui.Watch(func() bool { return scripts.Get().revision == revision.Get() }, func(done, _ bool) {
		refreshing.Set(!done)
	})
	refresh := func() {
		if scripts.Peek().revision != revision.Peek() {
			return
		}
		if working.Peek() {
			refreshing.Set(false)
			return
		}
		revision.Set(revision.Peek() + 1)
	}
	ui.DynamicOn(func() bool { return len(scripts.Get().items) > 0 }, func(hasScripts bool) {
		if !hasScripts {
			refreshablePlaceholder(refreshing, refresh, func() string {
				if scripts.Get().revision < 0 {
					return "正在加载…"
				}
				return "空空如也~"
			}, func() string { return scripts.Get().message })
			return
		}
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Direction(s.Vertical), s.Overflow(s.Scroll)).
			TrackScroll(scroll).PullToRefresh(refreshing, refresh).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(12, 16, 16), s.Gap(12)).Children(func() {
				ui.Dynamic(func() {
					data := scripts.Get()
					chartMessage(data.message)
					enabledCount := 0
					for _, script := range data.items {
						if script.Enabled {
							enabledCount++
						}
					}
					ui.Text(fmt.Sprintf("共 %d 个脚本 · %d 个已启用", len(data.items), enabledCount)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					for _, script := range data.items {
						lxScriptCard(script, working.Get, func(enabled bool) {
							update("/sources/lx-enabled", map[string]any{"id": script.ID, "enabled": enabled})
						}, func() { managing.Set(&script) })
					}
				})
			})
		})
	})
	toolActionSheet(importOptions, "添加音源脚本", func(_ *struct{}, closeSheet func()) {
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Background), s.Radius(12)).Children(func() {
			ui.Button("通过文件添加").Style(songActionStyle()).OnClick(func() {
				closeSheet()
				go func() {
					request, cancel := context.WithTimeout(ctx, 10*time.Minute)
					defer cancel()
					source, err := pickLxScript(request)
					mygo.RunOnMain(func() {
						if ctx.Err() != nil {
							return
						}
						if err != nil {
							view.Toast(err.Error())
							return
						}
						if source != "" {
							fileImport.Set(&lxFileImport{Content: source})
						}
					})
				}()
			})
			ui.Button("通过 URL 添加").Style(songActionStyle()).OnClick(func() {
				closeSheet()
				urlImport.Set(&lxUrlImport{})
			})
		})
	})
	toolActionSheet(fileImport, "导入音源脚本", func(item *lxFileImport, closeSheet func()) {
		script := ui.NewSignal(item.Content)
		validating := ui.NewSignal(false)
		validation := ui.NewSignalFunc(lxValidation{}, nil)
		validationErr := ui.NewSignal("")
		importing := ui.NewSignal(false)
		importErr := ui.NewSignal("")
		dialogCtx, cancelDialog := context.WithCancel(ctx)
		ui.OnCleanup(cancelDialog)
		var seq int
		var pendingCancel context.CancelFunc
		validate := func(source string) {
			if pendingCancel != nil {
				pendingCancel()
			}
			seq++
			mine := seq
			validation.Set(lxValidation{})
			validationErr.Set("")
			importErr.Set("")
			if strings.TrimSpace(source) == "" {
				validating.Set(false)
				return
			}
			validating.Set(true)
			request, cancel := context.WithTimeout(dialogCtx, 30*time.Second)
			pendingCancel = cancel
			go func() {
				var data lxValidation
				err := call(request, "/sources/lx-validate", map[string]string{"script": source}, &data)
				mygo.RunOnMain(func() {
					cancel()
					if dialogCtx.Err() != nil || mine != seq {
						return
					}
					validating.Set(false)
					if err != nil {
						validationErr.Set(err.Error())
						return
					}
					validation.Set(data)
				})
			}()
		}
		ui.Watch(script.Get, func(source, _ string) { validate(source) })
		ui.Text("已内置免费音源，也可粘贴洛雪自定义源脚本（.js）内容添加其他音源。").
			Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.TextArea(script).Placeholder("粘贴洛雪自定义源脚本（.js）内容").ReadOnly(importing.Get).Label("脚本内容").
			Style(s.Width(s.Fill), s.Height(180), s.FontSize(13))
		ui.Dynamic(func() {
			if strings.TrimSpace(script.Get()) == "" {
				return
			}
			if validating.Get() {
				ui.Text("正在校验脚本…").Style(s.FontSize(13))
				return
			}
			if err := validationErr.Get(); err != "" {
				ui.Text("✗ 校验失败："+err).Style(s.FontSize(13), s.TextColor(s.Palette.Danger), s.MaxLines(4))
				return
			}
			data := validation.Get()
			if data.Token != "" {
				name := data.Name
				if name == "" {
					name = "未命名脚本"
				}
				ui.Text("✓ 校验通过："+name).Style(s.FontSize(13), s.TextColor(s.Palette.Accent))
				if len(data.Platforms) > 0 {
					ui.Text("可提供音源："+lxPlatformNames(data.Platforms)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
				}
			}
		})
		ui.Dynamic(func() { chartMessage(importErr.Get()) })
		ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			actionSize := s.Of(s.Width(0), s.Grow(1), s.Height(44))
			ui.Button("取消").Style(actionSize).Disabled(importing.Get).OnClick(closeSheet)
			ui.PrimaryButton("导入").Style(actionSize).Disabled(func() bool {
				return importing.Get() || validating.Get() || validation.Get().Token == "" || validationErr.Get() != ""
			}).OnClick(func() {
				data := validation.Peek()
				if data.Token == "" || importing.Get() {
					return
				}
				importing.Set(true)
				importErr.Set("")
				name := data.Name
				if name == "" {
					name = "未命名脚本"
				}
				go func() {
					request, cancel := context.WithTimeout(dialogCtx, 15*time.Second)
					defer cancel()
					var result struct{ Message string }
					err := call(request, "/sources/lx-import", map[string]string{"token": data.Token, "name": name}, &result)
					mygo.RunOnMain(func() {
						if dialogCtx.Err() != nil {
							return
						}
						importing.Set(false)
						if err != nil {
							importErr.Set(err.Error())
							return
						}
						closeSheet()
						if result.Message != "" {
							view.Toast(result.Message)
						}
						revision.Set(revision.Get() + 1)
					})
				}()
			})
		})
	})
	ui.DialogFor(urlImport, func(_ *lxUrlImport, panel ui.Element) {
		address := ui.NewSignal("")
		adding := ui.NewSignal(false)
		errMessage := ui.NewSignal("")
		dialogCtx, cancelDialog := context.WithCancel(ctx)
		ui.OnCleanup(cancelDialog)
		panel.Label("通过 URL 添加").Children(func() {
			ui.Text("通过 URL 添加").Style(s.FontSize(18), s.FontWeight(s.Semibold))
			ui.TextInput(address).Placeholder("https://example.com/source.js").Label("URL").ReadOnly(adding.Get).Style(s.Width(s.Fill))
			ui.Dynamic(func() { chartMessage(errMessage.Get()) })
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("取消").Disabled(adding.Get).OnClick(func() { urlImport.Set(nil) })
				ui.PrimaryButton("添加").Disabled(adding.Get).OnClick(func() {
					value := strings.TrimSpace(address.Peek())
					if value == "" {
						errMessage.Set("请填写脚本 URL")
						return
					}
					if adding.Get() {
						return
					}
					adding.Set(true)
					errMessage.Set("")
					go func() {
						request, cancel := context.WithTimeout(dialogCtx, 70*time.Second)
						var validated lxValidation
						err := call(request, "/sources/lx-validate-url", map[string]string{"url": value}, &validated)
						cancel()
						if err != nil {
							mygo.RunOnMain(func() {
								if dialogCtx.Err() != nil {
									return
								}
								adding.Set(false)
								errMessage.Set(err.Error())
							})
							return
						}
						name := validated.Name
						if name == "" {
							name = "未命名脚本"
						}
						request, cancel = context.WithTimeout(dialogCtx, 15*time.Second)
						defer cancel()
						var result struct{ Message string }
						err = call(request, "/sources/lx-import", map[string]string{"token": validated.Token, "name": name}, &result)
						mygo.RunOnMain(func() {
							if dialogCtx.Err() != nil {
								return
							}
							adding.Set(false)
							if err != nil {
								errMessage.Set(err.Error())
								return
							}
							urlImport.Set(nil)
							view.Toast("添加成功")
							revision.Set(revision.Get() + 1)
						})
					}()
				})
			})
		})
	})
	toolActionSheet(managing, "在线音源脚本", func(script *lxScript, closeSheet func()) {
		ui.Text(script.Name).Style(s.FontSize(18), s.FontWeight(s.Semibold), s.MaxLines(2), s.Padding(8, 12))
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Background), s.Radius(12)).Children(func() {
			toggleLabel := "启用"
			if script.Enabled {
				toggleLabel = "禁用"
			}
			ui.Button(toggleLabel).Style(songActionStyle()).OnClick(func() {
				closeSheet()
				update("/sources/lx-enabled", map[string]any{"id": script.ID, "enabled": !script.Enabled})
			})
			ui.Button("删除脚本").Style(songActionStyle(), s.TextColor(s.Palette.Danger)).OnClick(func() {
				closeSheet()
				deleting.Set(script)
			})
		})
	})
	ui.DialogFor(deleting, func(script *lxScript, panel ui.Element) {
		panel.Label("删除脚本").Children(func() {
			ui.Text("删除脚本").Style(s.FontSize(18), s.FontWeight(s.Semibold))
			ui.Text("确定删除「" + script.Name + "」吗？删除后使用该脚本的在线音源将无法播放。").Style(s.MaxLines(5))
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("取消").OnClick(func() { deleting.Set(nil) })
				ui.PrimaryButton("删除").OnClick(func() {
					deleting.Set(nil)
					update("/sources/lx-delete", map[string]any{"id": script.ID})
				})
			})
		})
	})
}

func lxScriptCard(script lxScript, busy func() bool, toggle func(bool), more func()) {
	enabled := ui.NewSignal(script.Enabled)
	ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Background(s.Palette.Surface), s.Radius(12), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(3)).Children(func() {
				ui.Text(script.Name).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.SingleLine(true))
				if text := lxMetadata(script.Author, script.Version); text != "" {
					ui.Text(text).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				}
			})
			ui.Switch(enabled, "").Label(script.Name + " 启用").Disabled(busy).OnChange(func() {
				next := enabled.Peek()
				enabled.Set(script.Enabled)
				toggle(next)
			})
			ui.Button("").Label("更多操作").Style(flatControl(), s.Size(36), s.MinWidth(36), s.Padding(0), s.Radius(18)).
				Disabled(busy).OnClick(more).Children(func() {
				ui.Icon(moreIcon).Style(s.FontSize(18), s.TextColor(s.Palette.Text))
			})
		})
		if script.Description != "" {
			ui.Text(script.Description).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
		}
		if len(script.Platforms) > 0 {
			ui.Text("提供音源："+lxPlatformNames(script.Platforms)).Style(s.FontSize(12), s.TextColor(s.Palette.Accent), s.MaxLines(2))
		}
		if script.LoadError != "" {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Icon(warningIcon).Style(s.Size(14), s.TextColor(s.Palette.Danger))
				ui.Text(script.LoadError).Style(s.Grow(1), s.Width(0), s.FontSize(12), s.TextColor(s.Palette.Danger), s.MaxLines(3))
			})
		}
		if !script.Enabled {
			ui.Text("已禁用").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
	})
}

func lxMetadata(author, version string) string {
	var values []string
	if version != "" {
		values = append(values, "v"+version)
	}
	if author != "" {
		values = append(values, author)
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
	names := map[string]string{"wy": "网易云", "tx": "QQ 音乐", "kg": "酷狗", "kw": "酷我", "mg": "咪咕", "local": "本地"}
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

func openLxSourceEditor(router *ui.Router, id string) {
	path := "/sources/lx"
	if id != "" {
		path += "?" + url.Values{"id": {id}}.Encode()
	}
	router.Push(path)
}

type lxEditDetails struct{ Name, URL string }

func lxSourceEditor(router *ui.Router, route *ui.Route, scroll *ui.ScrollState) {
	type editorRoute struct {
		active bool
		id     string
	}
	ui.DynamicOn(func() editorRoute {
		if router.Path() != "/sources/lx" {
			return editorRoute{}
		}
		return editorRoute{true, route.Query("id")}
	}, func(editor editorRoute) {
		if !editor.active {
			return
		}
		title := "添加 LX 音源"
		if editor.id != "" {
			title = "编辑 LX 音源"
		}
		toolTopBar(router, title, nil, nil)
		if editor.id == "" {
			lxSourceForm(router, "", lxEditDetails{}, scroll)
			return
		}
		loadExplorePart(editor.id, func(ctx context.Context, id string) (lxEditDetails, error) {
			var details lxEditDetails
			err := call(ctx, "/sources/lx-edit-details", map[string]string{"id": id}, &details)
			return details, err
		}, func(details lxEditDetails) { lxSourceForm(router, editor.id, details, scroll) })
	})
}

func lxSourceForm(router *ui.Router, id string, details lxEditDetails, scroll *ui.ScrollState) {
	sourceEditorBody(scroll, func() {
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		view := ui.Current()
		name := ui.NewSignal(details.Name)
		address := ui.NewSignal(details.URL)
		working := ui.NewSignal(false)
		failure := ui.NewSignal("")
		save := func() {
			if working.Peek() {
				return
			}
			displayName := strings.TrimSpace(name.Peek())
			scriptURL := strings.TrimSpace(address.Peek())
			if id == "" && scriptURL == "" {
				failure.Set("请填写脚本 URL")
				return
			}
			working.Set(true)
			failure.Set("")
			go func() {
				var err error
				var result struct{ Message string }
				if scriptURL == "" {
					request, stop := context.WithTimeout(ctx, 15*time.Second)
					err = call(request, "/sources/lx-rename", map[string]string{"id": id, "name": displayName}, &result)
					stop()
				} else {
					args := map[string]string{"url": scriptURL}
					if id != "" {
						args["id"] = id
					}
					request, stop := context.WithTimeout(ctx, 70*time.Second)
					var validated lxValidation
					err = call(request, "/sources/lx-validate-url", args, &validated)
					stop()
					if err == nil && ctx.Err() == nil {
						request, stop := context.WithTimeout(ctx, 15*time.Second)
						err = call(request, "/sources/lx-import", map[string]string{"token": validated.Token, "name": displayName}, &result)
						stop()
					}
				}
				view.Post(func() {
					if ctx.Err() != nil {
						return
					}
					working.Set(false)
					if err != nil {
						failure.Set(err.Error())
						return
					}
					view.Toast("保存成功")
					router.Back()
				})
			}()
		}
		ui.Text("名称")
		ui.TextInput(name).ReadOnly(working.Get).Label("名称").Style(s.Width(s.Fill))
		ui.Text("脚本 URL")
		ui.TextInput(address).ReadOnly(working.Get).OnChange(func() { failure.Set("") }).Label("脚本 URL").Style(s.Width(s.Fill))
		ui.Dynamic(func() { chartMessage(failure.Get()) })
		ui.PrimaryButton(func() string {
			if working.Get() {
				return "正在保存…"
			}
			return "保存"
		}).Style(s.Width(s.Fill)).Disabled(working.Get).OnClick(save)
	})
}
