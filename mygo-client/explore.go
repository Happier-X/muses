package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type searchPlatform struct{ ID, Name string }

type onlineSearch struct {
	Keyword, Platform string
	Page, Revision    int
}

type searchPage struct {
	PageID   string
	HasMore  bool
	Songs    []song
	Messages []struct{ Text string }
}

func (v *screen) exploreScreen(router *ui.Router) {
	query := ui.NewSignal("")
	platform := ui.NewSignal("全部平台")
	submitted := ui.NewSignal(onlineSearch{})
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center)).Children(func() {
		ui.Text("探索").Style(s.FontSize(18), s.FontWeight(s.Semibold))
	})
	ui.DynamicOn(func() bool { return router.Path() == "/explore" }, func(visible bool) {
		if !visible {
			return
		}
		loadPart("/explore/platforms", func(ctx context.Context, path string) ([]searchPlatform, error) {
			var result struct{ Platforms []searchPlatform }
			err := call(ctx, path, nil, &result)
			return result.Platforms, err
		}, func(platforms []searchPlatform) {
			names := []string{"全部平台"}
			ids := make(map[string]string, len(platforms))
			for _, item := range platforms {
				names = append(names, item.Name)
				ids[item.Name] = item.ID
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(0, 16)).Children(func() {
				ui.TextInput(query).Placeholder("搜索歌曲、歌手或专辑").Style(s.Grow(1), s.Width(0), s.Height(40),
					s.Background(s.Palette.Surface), s.BorderWidth(0), s.Radius(20), s.FontSize(16))
				ui.Button("搜索").Style(flatControl()).Disabled(func() bool { return strings.TrimSpace(query.Get()) == "" }).
					OnClick(func() {
						submitted.Set(onlineSearch{strings.TrimSpace(query.Get()), ids[platform.Get()], 1, submitted.Get().Revision + 1})
					})
			})
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, 16)).Children(func() {
				ui.Select(platform, names).Style(flatControl(), s.Height(40))
			})
		})
		ui.DynamicOn(submitted.Get, func(request onlineSearch) {
			if request.Keyword == "" {
				return
			}
			ui.Errored(func(err error, retry func()) {
				ui.Text(err.Error()).Style(s.Padding(0, 16), s.MaxLines(4))
				ui.Button("重试").Style(flatControl()).OnClick(retry)
			}, func() {
				ui.Loading(func() {
					ui.Text("正在搜索…").Style(s.Padding(0, 16))
				}, func() {
					result := ui.NewAsync(func() onlineSearch { return request }, func(ctx context.Context, params onlineSearch) (searchPage, error) {
						ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
						defer cancel()
						var data searchPage
						args := map[string]any{"keyword": params.Keyword, "platform": params.Platform, "page": params.Page}
						err := call(ctx, "/explore/search", args, &data)
						return data, err
					})
					ui.Dynamic(func() { v.searchResults(submitted, request, result.Get()) })
				})
			})
		})
	})
}

func (v *screen) searchResults(submitted *ui.Signal[onlineSearch], request onlineSearch, page searchPage) {
	if len(page.Messages) > 0 {
		messages := make([]string, 0, len(page.Messages))
		for _, message := range page.Messages {
			messages = append(messages, message.Text)
		}
		ui.Text(strings.Join(messages, "；")).Style(s.Padding(0, 16), s.TextColor(s.Palette.TextMuted), s.MaxLines(3))
	}
	if len(page.Songs) == 0 {
		ui.Text("没有找到歌曲").Style(s.Padding(0, 16), s.TextColor(s.Palette.TextMuted), s.Grow(1))
	} else {
		ui.List(page.Songs, func(track song) string { return track.ID }, func(track song, _ ui.ListRow) {
			args := map[string]string{"songId": track.ID, "scope": "search", "pageId": page.PageID}
			v.songRow(track, command{"/player/play", args})
		}).RowHeight(songRowHeight).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, 12))
	}
	if request.Page > 1 || page.HasMore {
		goTo := func(page int) {
			next := request
			next.Page = page
			submitted.Set(next)
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(0, 16)).Children(func() {
			ui.Button("上一页").Style(flatControl()).Disabled(func() bool { return request.Page <= 1 }).OnClick(func() { goTo(request.Page - 1) })
			ui.Text(fmt.Sprintf("第 %d 页", request.Page)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			ui.Button("下一页").Style(flatControl()).Disabled(func() bool { return !page.HasMore }).OnClick(func() { goTo(request.Page + 1) })
		})
	}
}

func bottomNavigation(router *ui.Router) {
	ui.DynamicOn(func() string {
		switch path := router.Path(); path {
		case "/", "/albums", "/artists":
			return "/"
		case "/explore", "/mine":
			return path
		default:
			return ""
		}
	}, func(active string) {
		if active == "" {
			return
		}
		tabs := []struct{ path, label string }{{"/explore", "探索"}, {"/", "曲库"}, {"/mine", "我的"}}
		ui.Row().Style(s.Width(s.Fill), s.Height(48), s.Padding(0, 12), s.Align(s.Center)).Children(func() {
			for _, tab := range tabs {
				color := s.Palette.TextMuted
				if tab.path == active {
					color = s.Palette.Accent
				}
				ui.Button(tab.label).Style(flatControl(), s.Width(0), s.Grow(1), s.Height(44), s.TextColor(color)).
					OnClick(func() {
						if tab.path != active {
							router.Replace(tab.path)
						}
					})
			}
		})
	})
}
