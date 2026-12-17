package main

import (
	"context"
	"fmt"
	"net/url"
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
	Parent      *string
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
	canConnect := func() bool {
		return strings.TrimSpace(server.Get()) != "" && strings.TrimSpace(username.Get()) != "" &&
			(password.Get() != "" || (initial.ID != "" &&
				strings.TrimRight(strings.TrimSpace(server.Get()), "/") == strings.TrimRight(initial.URL, "/") &&
				strings.TrimSpace(username.Get()) == initial.Username))
	}
	run := func(status *ui.Signal[string], endpoint string, body map[string]any, fetch func(context.Context, string, any) (func(), error)) {
		if working.Get() {
			return
		}
		working.Set(true)
		status.Set("正在连接 WebDAV…")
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
	browse := func(path string) {
		requestedPath.Set(path)
		args := connection()
		args["path"] = path
		run(browserStatus, "/sources/webdav-browse", args, func(ctx context.Context, endpoint string, args any) (func(), error) {
			var data webDavListing
			err := call(ctx, endpoint, args, &data)
			return func() {
				if browserOpen.Peek() {
					listing.Set(&data)
				}
			}, err
		})
	}
	save := func() {
		args := connection()
		args["name"], args["paths"] = name.Get(), slices.Clone(paths.Get())
		run(status, "/sources/webdav-save", args, func(ctx context.Context, endpoint string, args any) (func(), error) {
			var data struct{ Message string }
			err := call(ctx, endpoint, args, &data)
			return func() {
				password.Set("")
				close(data.Message)
			}, err
		})
	}
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Direction(s.Vertical), s.Overflow(s.ScrollY), s.Align(s.Center)).
		Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(640), s.Padding(8, 16, 16), s.Gap(10),
				s.Radius(16), s.Background(s.Palette.Surface)).Children(func() {
				field := s.Of(s.Width(s.Fill), s.Height(44), s.Background(s.Palette.Background), s.Radius(10))
				ui.Text("音源名称")
				ui.TextInput(name).ReadOnly(working.Get).Label("音源名称").Style(field)
				ui.Text("服务器地址")
				ui.TextInput(server).Placeholder("https://nas.example.com/dav").ReadOnly(working.Get).Label("服务器地址").Style(field)
				ui.Text("用户名")
				ui.TextInput(username).ReadOnly(working.Get).Label("用户名").Style(field)
				hint := "密码"
				if initial.ID != "" {
					hint = "密码留空时保留原密码"
				}
				ui.Text("密码")
				ui.TextInput(password).Password(true).Placeholder(hint).ReadOnly(working.Get).Label("密码").Style(field)
				ui.Text(func() string {
					if selected := paths.Get(); len(selected) > 0 {
						return "已选目录：" + strings.Join(selected, "、")
					}
					return "请选择要扫描的目录"
				}).Style(s.MaxLines(3), s.TextColor(s.Palette.TextMuted))
				ui.Button("选择目录").Style(flatControl()).Disabled(func() bool { return working.Get() || !canConnect() }).
					OnClick(func() {
						draft.Set(slices.Clone(paths.Peek()))
						listing.Set(nil)
						browserOpen.Set(true)
						browse("/")
					})
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
					ui.Button("取消").Disabled(working.Get).OnClick(func() { close("") })
					ui.PrimaryButton("保存").Disabled(func() bool {
						return working.Get() || !canConnect() || len(paths.Get()) == 0
					}).OnClick(save)
				})
				ui.Dynamic(func() {
					if text := status.Get(); text != "" {
						ui.Text(text).Style(s.MaxLines(3), s.TextColor(s.Palette.TextMuted))
					}
				})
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
					webDavBrowser(result, draft, working.Get, browse)
				} else {
					ui.Box().Style(s.Width(s.Fill), s.Height(0), s.Grow(1))
				}
			})
			ui.Dynamic(func() {
				if text := browserStatus.Get(); text != "" {
					ui.Text(text).Style(s.MaxLines(2), s.TextColor(s.Palette.TextMuted))
					if !working.Get() {
						ui.Button("重试").Style(flatControl()).OnClick(func() { browse(requestedPath.Peek()) })
					}
				}
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(func() string { return fmt.Sprintf("已选 %d 项", len(draft.Get())) }).Style(s.Width(0), s.Grow(1))
				ui.Button("取消").OnClick(func() { browserOpen.Set(false) })
				ui.PrimaryButton("完成选择").Disabled(func() bool { return working.Get() || listing.Get() == nil }).OnClick(func() {
					paths.Set(slices.Clone(draft.Peek()))
					browserOpen.Set(false)
				})
			})
		})
	})
}

func webDavBrowser(result *webDavListing, paths *ui.Signal[[]string], working func() bool, browse func(string)) {
	toggle := func(path string) {
		items := slices.Clone(paths.Get())
		if i := slices.Index(items, path); i >= 0 {
			items = slices.Delete(items, i, i+1)
		} else {
			items = append(items, path)
		}
		paths.Set(items)
	}
	selection := func(path string) string {
		if slices.Contains(paths.Get(), path) {
			return "取消选择"
		}
		return "选择"
	}
	ui.Text(result.Path).Label("当前目录 "+result.Path).Style(s.SingleLine(true), s.Width(s.Fill))
	ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Button("上一级").Style(flatControl()).Disabled(func() bool { return working() || result.Parent == nil }).
			OnClick(func() {
				if result.Parent != nil {
					browse(*result.Parent)
				}
			})
		ui.Button(func() string { return selection(result.Path) + "当前目录" }).
			Checked(func() bool { return slices.Contains(paths.Get(), result.Path) }).Style(flatControl()).Disabled(working).
			OnClick(func() { toggle(result.Path) })
		ui.Button("清空选择").Style(flatControl()).Disabled(func() bool { return working() || len(paths.Get()) == 0 }).
			OnClick(func() { paths.Set(nil) })
	})
	if len(result.Directories) == 0 {
		ui.Text("没有子目录").Style(s.Grow(1), s.TextColor(s.Palette.TextMuted))
	} else {
		ui.List(result.Directories, func(item webDavDirectory) string { return item.Path }, func(item webDavDirectory, _ ui.ListRow) {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Button(item.Name).Label("打开 "+item.Name).Style(flatControl(), s.Grow(1), s.Width(0)).
					Disabled(working).OnClick(func() { browse(item.Path) })
				ui.Button(func() string { return selection(item.Path) }).Label(func() string { return selection(item.Path) + " " + item.Name }).
					Checked(func() bool { return slices.Contains(paths.Get(), item.Path) }).
					Style(flatControl()).Disabled(working).OnClick(func() { toggle(item.Path) })
			})
		}).RowHeight(44).Style(s.Width(s.Fill), s.Height(0), s.Grow(1))
	}
}
