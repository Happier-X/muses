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

func webDavEditor(panel ui.Element, id string, close func(string)) {
	title := "添加 WebDAV 音源"
	if id != "" {
		title = "编辑 WebDAV 音源"
	}
	panel.Label(title).Children(func() {
		ui.Text(title).Style(s.FontSize(18), s.FontWeight(s.Semibold))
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
	run := func(endpoint string, body map[string]any, fetch func(context.Context, string, any) (func(), error)) {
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
		args := connection()
		args["path"] = path
		run("/sources/webdav-browse", args, func(ctx context.Context, endpoint string, args any) (func(), error) {
			var data webDavListing
			err := call(ctx, endpoint, args, &data)
			return func() { listing.Set(&data) }, err
		})
	}
	save := func() {
		args := connection()
		args["name"], args["paths"] = name.Get(), slices.Clone(paths.Get())
		run("/sources/webdav-save", args, func(ctx context.Context, endpoint string, args any) (func(), error) {
			var data struct{ Message string }
			err := call(ctx, endpoint, args, &data)
			return func() {
				password.Set("")
				close(data.Message)
			}, err
		})
	}
	ui.DynamicOn(listing.Get, func(result *webDavListing) {
		if result != nil {
			webDavBrowser(result, paths, working.Get, browse, func() { listing.Set(nil) })
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			field := s.Of(s.Width(s.Fill), s.Height(38), s.Background(s.Palette.Surface), s.Radius(8))
			ui.TextInput(name).Label("音源名称").Placeholder("音源名称").ReadOnly(working.Get).Style(field)
			ui.TextInput(server).Label("服务器地址").Placeholder("服务器地址，如 https://nas.example.com/dav").ReadOnly(working.Get).Style(field)
			ui.TextInput(username).Label("用户名").Placeholder("用户名").ReadOnly(working.Get).Style(field)
			hint := "密码"
			if initial.ID != "" {
				hint = "密码留空时保留原密码"
			}
			ui.TextInput(password).Password(true).Label("密码").Placeholder(hint).ReadOnly(working.Get).Style(field)
			ui.Text(func() string {
				if selected := paths.Get(); len(selected) > 0 {
					return "已选目录：" + strings.Join(selected, "、")
				}
				return "请选择要扫描的目录"
			}).Style(s.MaxLines(3), s.TextColor(s.Palette.TextMuted))
			ui.Button("连接并浏览目录").Style(flatControl()).Disabled(func() bool { return working.Get() || !canConnect() }).
				OnClick(func() { browse("/") })
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("取消").Disabled(working.Get).OnClick(func() { close("") })
				ui.PrimaryButton("保存").Disabled(func() bool {
					return working.Get() || !canConnect() || len(paths.Get()) == 0
				}).OnClick(save)
			})
		})
	})
	ui.Dynamic(func() {
		if text := status.Get(); text != "" {
			ui.Text(text).Style(s.MaxLines(3), s.TextColor(s.Palette.TextMuted))
		}
	})
}

func webDavBrowser(result *webDavListing, paths *ui.Signal[[]string], working func() bool, browse func(string), back func()) {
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
	ui.Text(result.Path).Label("当前目录 " + result.Path).Style(s.SingleLine(true), s.Width(s.Fill))
	ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Button("上一级").Style(flatControl()).Disabled(func() bool { return working() || result.Parent == nil }).
			OnClick(func() {
				if result.Parent != nil {
					browse(*result.Parent)
				}
			})
		ui.Button(func() string { return selection(result.Path) + "当前目录" }).Style(flatControl()).Disabled(working).
			OnClick(func() { toggle(result.Path) })
	})
	if len(result.Directories) == 0 {
		ui.Text("没有子目录").Style(s.TextColor(s.Palette.TextMuted))
	} else {
		ui.List(result.Directories, func(item webDavDirectory) string { return item.Path }, func(item webDavDirectory, _ ui.ListRow) {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Button(item.Name).Label("打开 " + item.Name).Style(flatControl(), s.Grow(1), s.Width(0)).
					Disabled(working).OnClick(func() { browse(item.Path) })
				ui.Button(func() string { return selection(item.Path) }).Label(func() string { return selection(item.Path) + " " + item.Name }).
					Style(flatControl()).Disabled(working).OnClick(func() { toggle(item.Path) })
			})
		}).RowHeight(44).Style(s.Width(s.Fill), s.Height(200))
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(func() string { return fmt.Sprintf("已选 %d 项", len(paths.Get())) }).Style(s.Grow(1))
		ui.Button("清空选择").Style(flatControl()).Disabled(func() bool { return working() || len(paths.Get()) == 0 }).
			OnClick(func() { paths.Set(nil) })
		ui.PrimaryButton("完成选择").Disabled(working).OnClick(back)
	})
}
