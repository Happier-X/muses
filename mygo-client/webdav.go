package main

import (
	"context"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type webDavSettings struct {
	ID, Name, URL, Username string
	Paths                   []string
}

type webDavDirectory struct{ Name, Path string }

type webDavListing struct {
	Path        string
	Directories []webDavDirectory
}

func openWebDavEditor(router *ui.Router, id string) {
	target := "/sources/webdav"
	if id != "" {
		target += "?id=" + url.QueryEscape(id)
	}
	router.Push(target)
}

func webDavEditor(router *ui.Router, route *ui.Route) {
	view := ui.Current()
	type editorRoute struct {
		active bool
		id     string
	}
	ui.DynamicOn(func() editorRoute {
		if router.Path() != "/sources/webdav" {
			return editorRoute{}
		}
		return editorRoute{true, route.Query("id")}
	}, func(editor editorRoute) {
		if !editor.active {
			return
		}
		id := editor.id
		title := "添加 WebDAV 音源"
		if id != "" {
			title = "编辑 WebDAV 音源"
		}
		toolTopBar(router, title, nil, nil)
		close := func(notice string) {
			if notice != "" {
				view.Toast(notice)
			}
			router.Back()
		}
		if id == "" {
			webDavForm(webDavSettings{}, close)
			return
		}
		loadPart(id, func(ctx context.Context, id string) (webDavSettings, error) {
			var data webDavSettings
			err := call(ctx, "/sources/webdav-settings", map[string]string{"id": id}, &data)
			return data, err
		}, func(settings webDavSettings) { webDavForm(settings, close) })
	})
}

func webDavForm(initial webDavSettings, close func(string)) {
	const readingDirectory = "正在读取目录…"
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	name := ui.NewSignal(initial.Name)
	server := ui.NewSignal(initial.URL)
	username := ui.NewSignal(initial.Username)
	password := ui.NewSignal("")
	paths := ui.NewSignalFunc(slices.Clone(initial.Paths), slices.Equal)
	draft := ui.NewSignalFunc([]string(nil), slices.Equal)
	browserOpen := ui.NewSignal(false)
	browserStatus := ui.NewSignal("")
	requestedPath := ui.NewSignal("/")
	listing := ui.NewSignal[*webDavListing](nil)
	working := ui.NewSignal(false)
	status := ui.NewSignal("")
	connection := func() map[string]any {
		return map[string]any{"id": initial.ID, "url": strings.TrimSpace(server.Get()),
			"username": strings.TrimSpace(username.Get()), "password": password.Get()}
	}
	type requiredField struct {
		missing func() bool
		message string
		invalid *ui.Signal[bool]
	}
	required := func(missing func() bool, message string) requiredField {
		field := requiredField{missing: missing, message: message, invalid: ui.NewSignal(false)}
		ui.Watch(missing, func(empty, _ bool) {
			if !empty {
				field.invalid.Set(false)
			}
		})
		return field
	}
	blank := func(value *ui.Signal[string]) func() bool {
		return func() bool { return strings.TrimSpace(value.Get()) == "" }
	}
	nameField := required(func() bool { return initial.ID != "" && strings.TrimSpace(name.Get()) == "" }, "请填写显示名称")
	serverField := required(blank(server), "请填写服务器地址")
	usernameField := required(blank(username), "请填写用户名")
	passwordField := required(func() bool { return initial.ID == "" && strings.TrimSpace(password.Get()) == "" }, "请填写密码")
	directoryField := required(func() bool { return len(paths.Get()) == 0 }, "请选择目录")
	validate := func(fields ...requiredField) bool {
		valid := true
		for _, field := range fields {
			missing := field.missing()
			field.invalid.Set(missing)
			valid = valid && !missing
		}
		if !valid {
			status.Set("")
		}
		return valid
	}
	showFieldError := func(field requiredField) {
		ui.DynamicOn(field.invalid.Get, func(invalid bool) {
			if invalid {
				ui.Text(field.message).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			}
		})
	}
	run := func(status *ui.Signal[string], pending, endpoint string, body map[string]any, fetch func(context.Context, string, map[string]any) (func(), error)) {
		if working.Get() {
			return
		}
		working.Set(true)
		status.Set(pending)
		go func() {
			request, stop := context.WithTimeout(ctx, 30*time.Second)
			defer stop()
			done, err := fetch(request, endpoint, body)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				working.Set(false)
				if err != nil {
					status.Set(err.Error())
				} else {
					status.Set("")
					done()
				}
			})
		}()
	}
	const browseEndpoint = "/sources/webdav-browse"
	browse := func(directory string) {
		if working.Get() {
			return
		}
		requestedPath.Set(directory)
		args := connection()
		args["path"] = directory
		run(browserStatus, readingDirectory, browseEndpoint, args, func(ctx context.Context, endpoint string, args map[string]any) (func(), error) {
			var data webDavListing
			err := call(ctx, endpoint, args, &data)
			return func() {
				if browserOpen.Peek() {
					listing.Set(&data)
				}
			}, err
		})
	}
	openBrowser := func(directory string) {
		args := connection()
		args["path"] = "/"
		run(status, readingDirectory, browseEndpoint, args, func(ctx context.Context, endpoint string, args map[string]any) (func(), error) {
			var root webDavListing
			err := call(ctx, endpoint, args, &root)
			return func() {
				browserStatus.Set("")
				if directory == "/" {
					listing.Set(&root)
					browserOpen.Set(true)
					return
				}
				listing.Set(&webDavListing{Path: directory})
				browserOpen.Set(true)
				browse(directory)
			}, err
		})
	}
	save := func() {
		if !validate(nameField, serverField, usernameField, passwordField, directoryField) {
			return
		}
		args := connection()
		args["name"], args["paths"] = name.Get(), slices.Clone(paths.Get())
		run(status, "正在保存…", "/sources/webdav-save", args, func(ctx context.Context, endpoint string, args map[string]any) (func(), error) {
			var data struct{ Message string }
			err := call(ctx, endpoint, args, &data)
			return func() {
				password.Set("")
				close(data.Message)
			}, err
		})
	}
	sourceEditorBody(func() {
		field := s.Of(s.Width(s.Fill), s.Height(44), s.Background(s.Palette.Background), s.Radius(10))
		ui.Text("音源名称")
		ui.TextInput(name).ReadOnly(working.Get).Label("音源名称").Style(field)
		showFieldError(nameField)
		ui.Text("服务器地址")
		ui.TextInput(server).Placeholder("https://nas.example.com/dav").ReadOnly(working.Get).Label("服务器地址").Style(field)
		showFieldError(serverField)
		ui.Text("用户名")
		ui.TextInput(username).ReadOnly(working.Get).Label("用户名").Style(field)
		showFieldError(usernameField)
		hint := "密码"
		if initial.ID != "" {
			hint = "密码留空时保留原密码"
		}
		ui.Text("密码")
		passwordInput(password, "密码", func() string { return hint }, working.Get, field)
		showFieldError(passwordField)
		ui.Text(func() string {
			if selected := paths.Get(); len(selected) > 0 {
				return "已选目录：" + strings.Join(selected, "、")
			}
			if directoryField.invalid.Get() {
				return directoryField.message
			}
			return "请选择要扫描的目录"
		}).Style(s.MaxLines(3), s.TextColor(func() s.Color {
			if directoryField.invalid.Get() {
				return s.Palette.Danger
			}
			return s.Palette.TextMuted
		}))
		ui.Button(func() string {
			if working.Get() && status.Get() == readingDirectory {
				return readingDirectory
			}
			return "选择目录"
		}).Style(flatControl()).Disabled(working.Get).
			OnClick(func() {
				if !validate(serverField, usernameField, passwordField) {
					return
				}
				selected := paths.Peek()
				draft.Set(slices.Clone(selected))
				directory := "/"
				if len(selected) > 0 {
					directory = path.Dir(strings.TrimRight(selected[0], "/"))
					if directory == "." {
						directory = "/"
					}
				}
				openBrowser(directory)
			})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			ui.Button("取消").Disabled(working.Get).OnClick(func() { close("") })
			ui.PrimaryButton("保存").Disabled(working.Get).OnClick(save)
		})
		ui.Dynamic(func() {
			if text := status.Get(); text != "" {
				ui.Text(text).Style(s.MaxLines(3), s.TextColor(s.Palette.TextMuted))
			}
		})
	})
	ui.DialogBase(browserOpen, func(backdrop, panel ui.Element) {
		safe := ui.Current().SafeArea()
		backdrop.Style(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.End), s.Background(s.RGBA(0, 0, 0, .4)))
		panel.Label("选择目录").Style(s.Width(s.Fill), s.MaxWidth(560), s.Height(s.Percent(65)), s.MaxHeight(560),
			s.Direction(s.Vertical), s.Padding(12), s.PaddingBottom(func() float32 { return 16 + safe.Get().Bottom }),
			s.Gap(8), s.Radius(24, 24, 0, 0), s.Background(s.Palette.Surface),
			songSheetMotion, s.Enter(s.Y(32), s.Opacity(0)), s.Exit(s.Y(32), s.Opacity(0))).Children(func() {
			ui.Text("选择目录").Style(s.FontSize(20), s.FontWeight(s.Semibold))
			ui.DynamicOn(listing.Get, func(result *webDavListing) {
				if result != nil {
					webDavBrowser(result, draft, working, initial.ID == "", browse)
				} else {
					ui.Box().Style(s.Width(s.Fill), s.Height(0), s.Grow(1))
				}
			})
			ui.Dynamic(func() {
				if text := browserStatus.Get(); text != "" && !working.Get() {
					ui.Text(text).Style(s.MaxLines(2), s.TextColor(s.Palette.Danger))
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
						ui.Button("重试").Style(flatControl()).OnClick(func() { browse(requestedPath.Peek()) })
						ui.Button("关闭").Label("关闭目录读取错误").Style(flatControl()).OnClick(func() { browserStatus.Set("") })
					})
				}
			})
			ui.DynamicOn(func() bool { return !working.Get() && len(draft.Get()) > 0 }, func(canConfirm bool) {
				if canConfirm {
					ui.PrimaryButton("确定").Style(s.Width(s.Fill)).OnClick(func() {
						paths.Set(slices.Clone(draft.Peek()))
						browserOpen.Set(false)
					})
				}
			})
		})
	})
}

var webDavFolderIcon = playbackIcon("M3 5h7l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V7c0-.7.4-1.5 1-2zm1 2v10h16V9h-8.8l-2-2z")

func webDavBrowser(result *webDavListing, paths *ui.Signal[[]string], working *ui.Signal[bool], adding bool, browse func(string)) {
	toggle := func(path string) {
		items := slices.Clone(paths.Get())
		if i := slices.Index(items, path); i >= 0 {
			items = slices.Delete(items, i, i+1)
		} else {
			items = append(items, path)
		}
		paths.Set(items)
	}
	checkbox := func(directory, text, label string) {
		checked := ui.NewSignal(slices.Contains(paths.Peek(), directory))
		ui.Checkbox(checked, text).Label(label).Disabled(working.Get).OnChange(func() { toggle(directory) })
	}
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(40), s.Shrink(0), s.Direction(s.Horizontal),
		s.Overflow(s.Scroll), s.Align(s.Center), s.Gap(4)).Children(func() {
		crumb := func(name, label, directory string) {
			if directory == result.Path {
				ui.Text(name).Label(label).Style(s.Shrink(0), s.Padding(0, 12), s.FontWeight(s.Semibold))
				return
			}
			ui.Button(name).Label(label).Style(flatControl(), s.Shrink(0)).Disabled(working.Get).
				OnClick(func() { browse(directory) })
		}
		crumb("/", "根目录", "/")
		current := ""
		for _, segment := range strings.Split(strings.Trim(result.Path, "/"), "/") {
			if segment == "" {
				continue
			}
			current += "/" + segment
			directory := current
			ui.Text("›").Style(s.Shrink(0), s.TextColor(s.Palette.TextMuted))
			crumb(segment, "打开 "+directory, directory)
		}
	})
	if result.Path == "/" {
		checkbox("/", "选择根目录", "选择根目录")
	}
	refresh := func() { browse(result.Path) }
	ui.DynamicOn(working.Get, func(loading bool) {
		if loading {
			ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
				ui.Spinner().Style(s.Size(20))
				ui.Text("正在读取目录…").Style(s.TextColor(s.Palette.TextMuted))
			})
			return
		}
		if len(result.Directories) == 0 {
			refreshablePlaceholder(working, refresh, func() string {
				if adding {
					return "当前目录没有可添加的子文件夹。"
				}
				return "当前目录没有子文件夹。"
			}, func() string { return "" })
		} else {
			ui.List(result.Directories, func(item webDavDirectory) string { return item.Path }, func(item webDavDirectory, _ ui.ListRow) {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					checkbox(item.Path, "", "选择 "+item.Name)
					ui.Button("").Label("打开 "+item.Path).Style(flatControl(), s.Grow(1), s.Width(0), s.Height(s.Fill)).
						Disabled(working.Get).OnClick(func() { browse(item.Path) }).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
							ui.Icon(webDavFolderIcon).Style(s.FontSize(24), s.Shrink(0), s.TextColor(s.Palette.Accent))
							ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(2)).Children(func() {
								ui.Text(item.Name).Style(s.SingleLine(true), s.FontWeight(s.Semibold))
								ui.Text(item.Path).Style(s.SingleLine(true), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							})
						})
					})
				})
			}).RowHeight(52).Style(s.Width(s.Fill), s.Height(0), s.Grow(1)).PullToRefresh(working, refresh)
		}
	})
}
