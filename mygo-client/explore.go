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
	AppendTo          string
	Lyrics            bool
}

type lyricSnippet struct{ Before, Matched, After string }

type searchPage struct {
	PageID          string
	HasMore         bool
	Songs           []song
	Messages        []struct{ Text string }
	SongsWithLyrics int
	LyricSnippets   map[string]lyricSnippet
}

func (v *screen) onlineSearchScreen(router *ui.Router) {
	query := ui.NewSignal("")
	platform := ui.NewSignal("全部平台")
	platformIDs := map[string]string{}
	lyrics := ui.NewSignal(false)
	submitted := ui.NewSignal(onlineSearch{})
	page := ui.NewSignalFunc(searchPage{}, nil)
	lastSuccess := ui.NewSignal(onlineSearch{})
	loading := ui.NewSignal(false)
	status := ui.NewSignal("")
	scroll := ui.NewScrollState()
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Button("返回探索").Style(flatControl()).OnClick(router.Back)
		ui.Text("搜索").Style(s.FontSize(18), s.FontWeight(s.Semibold))
	})
	ui.DynamicOn(func() bool { return router.Path() == "/search" }, func(visible bool) {
		if !visible {
			return
		}
		start := func(keyword string) {
			scroll.ScrollTo(0, 0)
			page.Set(searchPage{})
			status.Set("")
			loading.Set(keyword != "")
			submitted.Set(onlineSearch{
				Keyword: keyword, Platform: platformIDs[platform.Get()], Lyrics: lyrics.Get(),
				Page: 1, Revision: submitted.Get().Revision + 1,
			})
		}
		submit := func() {
			if keyword := strings.TrimSpace(query.Get()); keyword != "" {
				start(keyword)
			}
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(0, 16)).Children(func() {
			ui.TextInput(query).Placeholder(func() string {
				if lyrics.Get() {
					return "输入记得的一句歌词"
				}
				return "搜索歌曲、歌手或专辑"
			}).OnSubmit(submit).Style(s.Grow(1), s.Width(0), s.Height(40),
				s.Background(s.Palette.Surface), s.BorderWidth(0), s.Radius(20), s.FontSize(16))
			ui.Button("搜索").Style(flatControl()).Disabled(func() bool { return strings.TrimSpace(query.Get()) == "" }).
				OnClick(submit)
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(0, 16)).Children(func() {
			for index, label := range []string{"在线", "歌词"} {
				isLyrics := index == 1
				ui.Button(label).Style(flatControl(), s.Height(40), s.TextColor(func() s.Color {
					if lyrics.Get() == isLyrics {
						return s.Palette.Accent
					}
					return s.Palette.Text
				})).OnClick(func() {
					if lyrics.Get() == isLyrics {
						return
					}
					lyrics.Set(isLyrics)
					keyword := ""
					if submitted.Get().Keyword != "" {
						keyword = strings.TrimSpace(query.Get())
					}
					start(keyword)
				})
			}
			ui.DynamicOn(lyrics.Get, func(isLyrics bool) {
				if isLyrics {
					return
				}
				loadPart("/explore/platforms", func(ctx context.Context, path string) ([]searchPlatform, error) {
					var result struct{ Platforms []searchPlatform }
					err := call(ctx, path, nil, &result)
					return result.Platforms, err
				}, func(platforms []searchPlatform) {
					names := []string{"全部平台"}
					for _, item := range platforms {
						names = append(names, item.Name)
						platformIDs[item.Name] = item.ID
					}
					ui.Select(platform, names).Style(flatControl(), s.Height(40))
				})
			})
		})
		type searchResult struct {
			request onlineSearch
			page    searchPage
			err     string
		}
		savedRequest, savedPage := lastSuccess.Peek(), page.Peek()
		result := ui.NewAsync(submitted.Get, func(ctx context.Context, params onlineSearch) (searchResult, error) {
			if params.Keyword == "" {
				return searchResult{request: params}, nil
			}
			if params == savedRequest {
				return searchResult{request: params, page: savedPage}, nil
			}
			request, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			var data searchPage
			args := map[string]any{"keyword": params.Keyword, "platform": params.Platform, "page": params.Page}
			if params.AppendTo != "" {
				args["appendTo"] = params.AppendTo
			}
			path := "/explore/search"
			if params.Lyrics {
				path = "/explore/search-lyrics"
				args = map[string]any{"keyword": params.Keyword}
			}
			err := call(request, path, args, &data)
			return searchResult{request: params, page: data, err: message(err)}, nil
		})
		ui.WatchFunc(result.Get, func(data, _ searchResult) {
			if data.request != submitted.Peek() {
				return
			}
			status.Set(data.err)
			if data.err == "" {
				lastSuccess.Set(data.request)
				page.Set(data.page)
			}
			loading.Set(false)
		}, nil)
		ui.Dynamic(func() {
			if err := status.Get(); err != "" {
				chartMessage(err)
			}
		})
		ui.Dynamic(func() {
			data := page.Get()
			if data.PageID == "" {
				if loading.Get() {
					chartMessage("正在搜索…")
				}
				return
			}
			v.searchResults(router, data, lastSuccess.Get().Lyrics, scroll, loading.Get, func() {
				if loading.Get() {
					return
				}
				next := lastSuccess.Get()
				next.Page++
				next.Revision = submitted.Get().Revision + 1
				next.AppendTo = data.PageID
				status.Set("")
				loading.Set(true)
				submitted.Set(next)
			})
		})
	})
}

func (v *screen) searchResults(router *ui.Router, page searchPage, lyrics bool, scroll *ui.ScrollState, loading func() bool, loadMore func()) {
	if len(page.Messages) > 0 {
		messages := make([]string, 0, len(page.Messages))
		for _, message := range page.Messages {
			messages = append(messages, message.Text)
		}
		ui.Text(strings.Join(messages, "；")).Style(s.Padding(0, 16), s.TextColor(s.Palette.TextMuted), s.MaxLines(3))
	}
	if len(page.Songs) == 0 {
		empty := "没有找到歌曲"
		if lyrics {
			empty = "没有找到匹配的歌词"
			if page.SongsWithLyrics == 0 {
				empty = "曲库中还没有可搜索的歌词"
			}
		}
		ui.Text(empty).Style(s.Padding(0, 16), s.TextColor(s.Palette.TextMuted), s.Grow(1))
	} else {
		scope, rowHeight := "search", songRowHeight
		if lyrics {
			scope, rowHeight = "lyrics", songRowHeight+36
		}
		list := ui.List(page.Songs, func(track song) string { return track.ID }, func(track song, _ ui.ListRow) {
			action := command{"/player/play", map[string]string{"songId": track.ID, "scope": scope, "pageId": page.PageID}}
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Width(0), s.Grow(1)).Children(func() {
						v.songRow(track, action)
					})
					if !lyrics {
						downloadSongButton(router, track.ID)
					}
					v.songMoreButton(track)
				})
				if snippet, ok := page.LyricSnippets[track.ID]; ok {
					ui.Button("").Label(snippet.Before+snippet.Matched+snippet.After).
						Disabled(v.busy.Get).OnClick(func() { v.send(action) }).
						Style(flatControl(), s.Width(s.Fill), s.Height(36), s.Padding(0, 12, 4, 68)).Children(func() {
						ui.RichText(func() {
							ui.Text(snippet.Before)
							ui.Text(snippet.Matched).Style(s.TextColor(s.Palette.Accent))
							ui.Text(snippet.After)
						}).Style(s.Width(s.Fill), s.FontSize(12), s.MaxLines(2), s.TextColor(s.Palette.TextMuted))
					})
				}
			})
		}).RowHeight(float32(rowHeight)).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, 12))
		list.TrackScroll(scroll)
	}
	if page.HasMore {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(0, 16)).Children(func() {
			ui.Text(fmt.Sprintf("已加载 %d 首", len(page.Songs))).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			ui.Button(func() string {
				if loading() {
					return "正在加载…"
				}
				return "加载更多"
			}).Style(flatControl()).Disabled(loading).OnClick(loadMore)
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
