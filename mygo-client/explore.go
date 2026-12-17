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

type librarySearchRequest struct {
	keyword  string
	revision int
}

type librarySearchResult struct {
	request         librarySearchRequest
	Results         searchPage
	Albums, Artists []collection
	err             string
}

func (v *screen) onlineSearchScreen(router *ui.Router, selected *ui.Signal[collectionSelection]) {
	query := ui.NewSignal("")
	platform := ui.NewSignal("全部平台")
	platformIDs := map[string]string{}
	lyrics := ui.NewSignal(false)
	submitted := ui.NewSignal(onlineSearch{})
	searchedKeyword := ui.NewMemo(func() string { return submitted.Get().Keyword })
	libraryRequest := ui.NewSignal(librarySearchRequest{})
	libraryResults := ui.NewSignalFunc(librarySearchResult{}, nil)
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
			request := onlineSearch{
				Keyword: keyword, Platform: platformIDs[platform.Get()], Lyrics: lyrics.Get(),
				Page: 1, Revision: submitted.Get().Revision + 1,
			}
			if request.Lyrics {
				libraryRequest.Set(librarySearchRequest{})
			} else {
				libraryRequest.Set(librarySearchRequest{keyword, request.Revision})
			}
			submitted.Set(request)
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
				return "搜索曲库或在线"
			}).OnSubmit(submit).Style(s.Grow(1), s.Width(0), s.Height(40),
				s.Background(s.Palette.Surface), s.BorderWidth(0), s.Radius(20), s.FontSize(16))
			ui.Button("搜索").Style(flatControl()).Disabled(func() bool { return strings.TrimSpace(query.Get()) == "" }).
				OnClick(submit)
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(0, 16)).Children(func() {
			for index, label := range []string{"综合", "歌词"} {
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
		savedLibrary := libraryResults.Peek()
		local := ui.NewAsync(libraryRequest.Get, func(ctx context.Context, params librarySearchRequest) (librarySearchResult, error) {
			if params == savedLibrary.request && savedLibrary.err == "" {
				return savedLibrary, nil
			}
			data := librarySearchResult{request: params}
			if params.keyword != "" {
				request, cancel := context.WithTimeout(ctx, 12*time.Second)
				defer cancel()
				data.err = message(call(request, "/explore/search-library", map[string]string{"keyword": params.keyword}, &data))
			}
			return data, nil
		})
		ui.WatchFunc(local.Get, func(data, _ librarySearchResult) {
			if data.request == libraryRequest.Peek() {
				libraryResults.Set(data)
			}
		}, nil)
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
			if searchedKeyword.Get() == "" {
				return
			}
			errText := status.Get()
			data := page.Get()
			loadMore := func() {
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
			}
			if lyrics.Get() {
				if errText != "" {
					chartMessage(errText)
				}
				if data.PageID != "" {
					v.lyricSearchResults(router, data, scroll)
				} else if loading.Get() {
					chartMessage("正在搜索…")
				}
				return
			}
			library := libraryResults.Get()
			localLoading := library.request != libraryRequest.Get()
			v.combinedSearchResults(router, selected, library, localLoading, data, errText, scroll, loading.Get, loadMore)
		})
	})
}

func (v *screen) lyricSearchResults(router *ui.Router, page searchPage, scroll *ui.ScrollState) {
	if len(page.Songs) == 0 {
		empty := "没有找到匹配的歌词"
		if page.SongsWithLyrics == 0 {
			empty = "曲库中还没有可搜索的歌词"
		}
		ui.Text(empty).Style(s.Padding(0, 16), s.TextColor(s.Palette.TextMuted), s.Grow(1))
		return
	}
	list := ui.List(page.Songs, func(track song) string { return track.ID }, func(track song, _ ui.ListRow) {
		v.searchSongRow(router, page, track, "lyrics")
	}).RowHeight(songRowHeight+36).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, 12))
	list.TrackScroll(scroll)
}

func (v *screen) searchSongRow(router *ui.Router, page searchPage, track song, scope string) {
	action := command{"/player/play", map[string]string{"songId": track.ID, "scope": scope, "pageId": page.PageID}}
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(songRowHeight), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Width(0), s.Grow(1)).Children(func() {
				v.songRow(track, action)
			})
			if scope == "search" {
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
}

func (v *screen) combinedSearchResults(router *ui.Router, selected *ui.Signal[collectionSelection],
	library librarySearchResult, localLoading bool, online searchPage, onlineError string,
	scroll *ui.ScrollState, loading func() bool, loadMore func(),
) {
	type resultRow struct {
		key  string
		show func()
	}
	rows := make([]resultRow, 0)
	addTitle := func(title string) {
		rows = append(rows, resultRow{"title-" + title, func() {
			ui.Text(title).Style(s.Width(s.Fill), s.Padding(8, 12, 4), s.FontSize(17), s.FontWeight(s.Semibold))
		}})
	}
	addMessage := func(key, text string) {
		rows = append(rows, resultRow{key, func() { chartMessage(text) }})
	}
	addCollections := func(title, field string, items []collection) {
		if len(items) == 0 {
			return
		}
		addTitle(title)
		for _, item := range items {
			rows = append(rows, resultRow{field + item.ID, func() {
				ui.Button("").Label(item.label()).OnClick(func() {
					selected.Set(collectionSelection{field: field, id: item.ID, title: item.label()})
					router.Push("/collection")
				}).Style(flatControl(), s.Width(s.Fill), s.Height(songRowHeight), s.Padding(10, 12), s.Radius(8)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
						ui.Text(item.cardTitle()).Style(s.FontSize(15), s.SingleLine(true))
						ui.Text(item.cardSubtitle()).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
					})
				})
			}})
		}
	}
	addTitle("曲库")
	switch {
	case localLoading:
		addMessage("local-status", "正在搜索曲库…")
	case library.err != "":
		addMessage("local-status", library.err)
	default:
		if len(library.Results.Songs) > 0 {
			addTitle("歌曲")
			for _, track := range library.Results.Songs {
				rows = append(rows, resultRow{"library-" + track.ID, func() {
					v.searchSongRow(router, library.Results, track, "library-search")
				}})
			}
		}
		addCollections("专辑", "albumId", library.Albums)
		addCollections("艺术家", "artistId", library.Artists)
		if len(library.Results.Songs)+len(library.Albums)+len(library.Artists) == 0 {
			addMessage("local-status", "曲库中没有匹配结果")
		}
	}
	addTitle("在线")
	if onlineError != "" {
		addMessage("online-status", onlineError)
	} else if online.PageID == "" && loading() {
		addMessage("online-status", "正在搜索在线音源…")
	} else if online.PageID != "" && len(online.Songs) == 0 {
		addMessage("online-status", "在线音源中没有找到歌曲")
	}
	for index, message := range online.Messages {
		addMessage(fmt.Sprintf("online-message-%d", index), message.Text)
	}
	for _, track := range online.Songs {
		rows = append(rows, resultRow{"online-" + track.ID, func() {
			v.searchSongRow(router, online, track, "search")
		}})
	}
	if online.HasMore {
		rows = append(rows, resultRow{"online-more", func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(0, 12)).Children(func() {
				ui.Text(fmt.Sprintf("已加载 %d 首", len(online.Songs))).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				ui.Button(func() string {
					if loading() {
						return "正在加载…"
					}
					return "加载更多"
				}).Style(flatControl()).Disabled(loading).OnClick(loadMore)
			})
		}})
	}
	list := ui.List(rows, func(row resultRow) string { return row.key }, func(row resultRow, _ ui.ListRow) {
		row.show()
	}).EstimatedRowHeight(songRowHeight).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, 12))
	list.TrackScroll(scroll)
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
