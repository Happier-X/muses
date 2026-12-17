package main

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type searchPlatform struct {
	ID, Name, Error string
	LoadedPage      int
	Results         searchPage
}

type groupedSearchResults struct {
	platforms []searchPlatform
	err       string
	loading   bool
	paging    map[string]bool
	liked     map[string]bool
}

type searchQualityOption struct {
	Key, Label string
	HighTier   bool
}

type searchQualityOptions struct {
	Quality   string
	Qualities []searchQualityOption
	err       string
}

type searchQualityControls struct {
	options   searchQualityOptions
	scroll    *ui.ScrollState
	retry     func()
	save      func(string)
	saveError string
}

type searchResultRow struct {
	key  string
	show func()
}

type onlineSearch struct {
	Keyword  string
	Revision int
	Lyrics   bool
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

func (v *screen) onlineSearchScreen(router *ui.Router, route *ui.Route, selected *ui.Signal[collectionSelection]) {
	query := ui.NewSignal("")
	entryKeyword := ""
	platform := ui.NewSignal("")
	lyrics := ui.NewSignal(false)
	submitted := ui.NewSignal(onlineSearch{})
	searchedKeyword := ui.NewMemo(func() string { return submitted.Get().Keyword })
	libraryRequest := ui.NewSignal(librarySearchRequest{})
	libraryResults := ui.NewSignalFunc(librarySearchResult{}, nil)
	page := ui.NewSignalFunc(searchPage{}, nil)
	groups := ui.NewSignalFunc([]searchPlatform(nil), nil)
	lastSuccess := ui.NewSignal(onlineSearch{})
	loading := ui.NewSignal(false)
	status := ui.NewSignal("")
	scroll := ui.NewScrollState()
	filterScroll := ui.NewScrollState()
	qualityScroll := ui.NewScrollState()
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Button("返回").Style(flatControl()).OnClick(router.Back)
		ui.Text("搜索").Style(s.FontSize(18), s.FontWeight(s.Semibold))
	})
	ui.DynamicOn(func() bool { return router.Path() == "/search" }, func(visible bool) {
		if !visible {
			return
		}
		view := ui.Current()
		routeContext, stopRoute := context.WithCancel(context.Background())
		pagesContext, stopPages := context.WithCancel(routeContext)
		ui.OnCleanup(stopRoute)
		refreshing := ui.NewSignal(false)
		refreshRevision := ui.NewSignal(0)
		endRefresh := func() {
			refreshRevision.Set(0)
			refreshing.Set(false)
		}
		qualityOptions := ui.NewSignalFunc(searchQualityOptions{}, nil)
		qualityRevision := ui.NewSignal(0)
		savedQualityHere := ui.NewSignal(false)
		type qualityRequest struct {
			active   bool
			revision int
		}
		qualityRequestKey := ui.NewMemo(func() qualityRequest {
			return qualityRequest{!lyrics.Get() && searchedKeyword.Get() != "", qualityRevision.Get()}
		})
		availableQualities := ui.NewAsync(qualityRequestKey.Get, func(ctx context.Context, key qualityRequest) (searchQualityOptions, error) {
			var options searchQualityOptions
			if key.active {
				request, cancel := context.WithTimeout(ctx, 25*time.Second)
				defer cancel()
				options.err = message(call(request, "/sources/lx-qualities", nil, &options))
			}
			return options, nil
		})
		ui.WatchFunc(availableQualities.Get, func(options, _ searchQualityOptions) { qualityOptions.Set(options) }, nil)
		likedOnline := ui.NewSignalFunc(map[string]bool(nil), nil)
		type favoriteRequest struct {
			pages    string
			revision int
		}
		favorites := ui.NewAsync(func() favoriteRequest {
			var ids []string
			for _, group := range groups.Get() {
				if group.Results.PageID != "" && len(group.Results.Songs) > 0 {
					ids = append(ids, group.Results.PageID)
				}
			}
			return favoriteRequest{strings.Join(ids, ","), v.favoritesRevision.Get()}
		}, func(ctx context.Context, params favoriteRequest) (map[string]bool, error) {
			if params.pages == "" {
				return nil, nil
			}
			request, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			var result struct{ LikedIDs []string }
			if err := call(request, "/explore/search-favorites", map[string][]string{"pageIds": strings.Split(params.pages, ",")}, &result); err != nil {
				return nil, nil
			}
			liked := make(map[string]bool, len(result.LikedIDs))
			for _, id := range result.LikedIDs {
				liked[id] = true
			}
			return liked, nil
		})
		ui.WatchFunc(favorites.Get, func(liked, _ map[string]bool) { likedOnline.Set(liked) }, nil)
		paging := ui.NewSignalFunc(map[string]bool{}, nil)
		setPaging := func(id string, loading bool) {
			next := maps.Clone(paging.Peek())
			if loading {
				next[id] = true
			} else {
				delete(next, id)
			}
			paging.Set(next)
		}
		start := func(keyword string) {
			stopPages()
			pagesContext, stopPages = context.WithCancel(routeContext)
			paging.Set(map[string]bool{})
			scroll.ScrollTo(0, 0)
			page.Set(searchPage{})
			groups.Set(nil)
			status.Set("")
			loading.Set(keyword != "")
			request := onlineSearch{
				Keyword: keyword, Lyrics: lyrics.Get(), Revision: submitted.Get().Revision + 1,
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
				endRefresh()
				start(keyword)
			}
		}
		searching := func() bool {
			return loading.Get() || (!lyrics.Get() && libraryResults.Get().request != libraryRequest.Get())
		}
		refresh := func() {
			keyword := submitted.Peek().Keyword
			if keyword == "" || searching() {
				endRefresh()
				return
			}
			refreshing.Set(true)
			if !lyrics.Peek() {
				qualityRevision.Set(qualityRevision.Peek() + 1)
			}
			start(keyword)
			refreshRevision.Set(submitted.Peek().Revision)
		}
		ui.Watch(func() string { return strings.TrimSpace(route.Query("keyword")) }, func(keyword, _ string) {
			if keyword == entryKeyword {
				return
			}
			entryKeyword = keyword
			lyrics.Set(false)
			query.Set(keyword)
			endRefresh()
			start(keyword)
		})
		ui.Watch(func() bool {
			revision := refreshRevision.Get()
			return revision > 0 && submitted.Get().Revision == revision && !searching()
		}, func(done, _ bool) {
			if done {
				endRefresh()
			}
		})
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
					endRefresh()
					start(submitted.Peek().Keyword)
				})
			}
			ui.Button("刷新").Style(flatControl()).Disabled(func() bool {
				return searchedKeyword.Get() == "" || searching() || refreshing.Get()
			}).OnClick(refresh)
		})
		type searchResult struct {
			request onlineSearch
			page    searchPage
			groups  []searchPlatform
			err     string
		}
		savedSearch := searchResult{request: lastSuccess.Peek(), page: page.Peek(), groups: groups.Peek()}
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
			if params == savedSearch.request {
				return savedSearch, nil
			}
			request, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			data := searchResult{request: params}
			args := map[string]string{"keyword": params.Keyword}
			if params.Lyrics {
				data.err = message(call(request, "/explore/search-lyrics", args, &data.page))
			} else {
				var grouped struct{ Platforms []searchPlatform }
				data.err = message(call(request, "/explore/search-groups", args, &grouped))
				data.groups = grouped.Platforms
			}
			return data, nil
		})
		ui.WatchFunc(result.Get, func(data, _ searchResult) {
			if data.request != submitted.Peek() {
				return
			}
			status.Set(data.err)
			if data.err == "" {
				lastSuccess.Set(data.request)
				page.Set(data.page)
				groups.Set(data.groups)
			}
			loading.Set(false)
		}, nil)
		loadMore := func(group searchPlatform) {
			if paging.Peek()[group.ID] || !group.Results.HasMore {
				return
			}
			setPaging(group.ID, true)
			parent := pagesContext
			keyword := submitted.Peek().Keyword
			go func() {
				request, cancel := context.WithTimeout(parent, 25*time.Second)
				defer cancel()
				var data searchPage
				err := call(request, "/explore/search", map[string]any{
					"keyword": keyword, "platform": group.ID, "page": group.LoadedPage + 1, "appendTo": group.Results.PageID,
				}, &data)
				view.Post(func() {
					if parent.Err() != nil {
						return
					}
					current := slices.Clone(groups.Peek())
					for index := range current {
						item := &current[index]
						if item.ID == group.ID && item.Results.PageID == group.Results.PageID {
							item.Error = message(err)
							if err == nil {
								item.Results = data
								item.LoadedPage++
							}
							groups.Set(current)
							break
						}
					}
					setPaging(group.ID, false)
				})
			}()
		}
		ui.DynamicOn(func() bool { return searchedKeyword.Get() != "" }, func(hasSearch bool) {
			if !hasSearch {
				ui.Box().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Align(s.Center), s.Justify(s.Center),
					s.Padding(0, 16)).Children(func() {
					ui.Text(func() string {
						if lyrics.Get() {
							return "输入一句歌词，找到曲库里的歌"
						}
						return "输入关键词搜索曲库或在线音源"
					}).Style(s.TextAlign(s.Center), s.TextColor(s.Palette.TextMuted))
				})
				return
			}
			rows := func() []searchResultRow {
				errText := status.Get()
				if lyrics.Get() {
					return v.lyricSearchRows(page.Get(), loading.Get(), errText)
				}
				library := libraryResults.Get()
				online := groupedSearchResults{platforms: groups.Get(), err: errText, loading: loading.Get(),
					paging: paging.Get(), liked: likedOnline.Get()}
				quality := searchQualityControls{
					options: qualityOptions.Get(),
					scroll:  qualityScroll,
					retry: func() {
						qualityOptions.Set(searchQualityOptions{})
						qualityRevision.Set(qualityRevision.Get() + 1)
					},
					save: func(key string) {
						savedQualityHere.Set(true)
						v.savePlaybackSetting("quality", key)
					},
				}
				if savedQualityHere.Get() {
					quality.saveError = v.settingsError.Get()
				}
				return v.combinedSearchRows(router, selected, library, library.request != libraryRequest.Get(),
					online, quality, filterScroll, platform, loadMore)
			}
			list := ui.List(rows, func(row searchResultRow) string { return row.key }, func(row searchResultRow, _ ui.ListRow) {
				row.show()
			}).EstimatedRowHeight(songRowHeight).KeepOffset(func() bool { return scroll.Y() <= 0 }).
				Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, 12, 16))
			list.TrackScroll(scroll).PullToRefresh(refreshing, refresh)
		})
	})
}

func (v *screen) lyricSearchRows(page searchPage, loading bool, errText string) []searchResultRow {
	if loading || errText != "" || len(page.Songs) == 0 {
		status := "没有找到匹配的歌词"
		if page.SongsWithLyrics == 0 {
			status = "曲库中还没有可搜索的歌词"
		}
		if loading {
			status = "正在搜索歌词…"
		} else if errText != "" {
			status = errText
		}
		return []searchResultRow{{"lyric-status", func() { chartMessage(status) }}}
	}
	rows := []searchResultRow{{"lyric-count", func() {
		ui.Text(fmt.Sprintf("歌词 · %d 首", len(page.Songs))).
			Style(s.Width(s.Fill), s.Padding(8, 12, 4), s.FontSize(17), s.FontWeight(s.Semibold))
	}}}
	for _, track := range page.Songs {
		rows = append(rows, searchResultRow{"lyrics-" + track.ID, func() {
			v.searchSongRow(page, track, "lyrics", "", true)
		}})
	}
	return rows
}

func (v *screen) searchSongRow(page searchPage, track song, scope, platform string, liked bool) {
	action := command{"/player/play", map[string]string{"songId": track.ID, "scope": scope, "pageId": page.PageID}}
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(songRowHeight), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Width(0), s.Grow(1)).Children(func() {
				subtitle := track.subtitle()
				if platform != "" {
					if subtitle == "" {
						subtitle = platform
					} else {
						subtitle = platform + " · " + subtitle
					}
				}
				v.songRowWithDetails(track, subtitle, action, func() bool { return v.player.Get().SongID == track.ID }, scope == "search", liked)
			})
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

func (v *screen) combinedSearchRows(router *ui.Router, selected *ui.Signal[collectionSelection],
	library librarySearchResult, localLoading bool, online groupedSearchResults, quality searchQualityControls,
	filterScroll *ui.ScrollState, platform *ui.Signal[string], loadMore func(searchPlatform),
) []searchResultRow {
	rows := make([]searchResultRow, 0)
	addTitle := func(title string) {
		rows = append(rows, searchResultRow{"title-" + title, func() {
			ui.Text(title).Style(s.Width(s.Fill), s.Padding(8, 12, 4), s.FontSize(17), s.FontWeight(s.Semibold))
		}})
	}
	addMessage := func(key, text string) {
		rows = append(rows, searchResultRow{key, func() { chartMessage(text) }})
	}
	addCollections := func(title, field string, items []collection) {
		if len(items) == 0 {
			return
		}
		addTitle(title)
		for _, item := range items {
			rows = append(rows, searchResultRow{field + item.ID, func() {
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
				rows = append(rows, searchResultRow{"library-" + track.ID, func() {
					v.searchSongRow(library.Results, track, "library-search", "", true)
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
	if online.err != "" {
		addMessage("online-status", online.err)
	} else if online.loading {
		addMessage("online-status", "正在搜索在线音源…")
	} else if len(online.platforms) == 0 {
		addMessage("online-status", "暂无可用在线音源")
	}
	active := platform.Get()
	if len(online.platforms) > 1 {
		rows = append(rows, searchResultRow{"online-filters", func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(44), s.Overflow(s.ScrollX), s.Padding(0, 12), s.Gap(8)).Children(func() {
				chip := func(id, label string) {
					color, background := s.Palette.Text, s.Transparent
					if id == active {
						color, background = s.Palette.Accent, s.Palette.Surface
					}
					ui.Button(label).Style(flatControl(), s.Shrink(0), s.Height(36), s.Radius(18),
						s.TextColor(color), s.Background(background)).OnClick(func() { platform.Set(id) })
				}
				chip("", "全部")
				for _, group := range online.platforms {
					label := group.Name
					if count := len(group.Results.Songs); count > 0 {
						label = fmt.Sprintf("%s %d", label, count)
					}
					chip(group.ID, label)
				}
			}).TrackScroll(filterScroll)
		}})
	}
	if quality.options.err != "" {
		addMessage("online-quality-error", "读取在线音质失败 · "+quality.options.err)
		rows = append(rows, searchResultRow{"online-quality-retry", func() {
			ui.Button("重试读取音质").Style(flatControl(), s.Height(36)).OnClick(quality.retry)
		}})
	}
	if len(quality.options.Qualities) > 0 {
		activeQuality := v.preferences.Get().Quality
		if activeQuality == "" {
			activeQuality = quality.options.Quality
		}
		rows = append(rows, searchResultRow{"online-qualities", func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(44), s.Align(s.Center), s.Overflow(s.ScrollX), s.Padding(0, 12), s.Gap(8)).Children(func() {
				ui.Text("音质").Style(s.Shrink(0), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				for _, option := range quality.options.Qualities {
					color, background := s.Palette.Text, s.Transparent
					if option.Key == activeQuality {
						color, background = s.Palette.Accent, s.Palette.Surface
					}
					ui.Button(option.Label).Style(flatControl(), s.Shrink(0), s.Height(36), s.Radius(18),
						s.TextColor(color), s.Background(background)).
						Disabled(v.settingsBusy.Get).OnClick(func() {
						if option.Key != activeQuality {
							quality.save(option.Key)
						}
					})
				}
			}).TrackScroll(quality.scroll)
		}})
		for _, option := range quality.options.Qualities {
			if option.Key == activeQuality && option.HighTier {
				addMessage("online-quality-hint", "高音质档取决于音源脚本能力，部分加密格式或编码可能无法播放。")
				break
			}
		}
	}
	if quality.saveError != "" {
		addMessage("online-quality-save-error", quality.saveError)
	}
	for _, group := range online.platforms {
		if active != "" && active != group.ID {
			continue
		}
		rows = append(rows, searchResultRow{"platform-" + group.ID, func() {
			ui.Text(group.Name).Style(s.Width(s.Fill), s.Padding(8, 12, 4), s.FontSize(15), s.FontWeight(s.Semibold))
		}})
		if group.Error != "" {
			addMessage("online-error-"+group.ID, group.Error)
		} else if len(group.Results.Songs) == 0 && !group.Results.HasMore {
			addMessage("online-empty-"+group.ID, "没有找到歌曲")
		}
		for _, track := range group.Results.Songs {
			rows = append(rows, searchResultRow{"online-" + group.ID + "-" + track.ID, func() {
				v.searchSongRow(group.Results, track, "search", group.Name, online.liked[track.ID])
			}})
		}
		if group.Results.HasMore {
			rows = append(rows, searchResultRow{"online-more-" + group.ID, func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(0, 12)).Children(func() {
					ui.Text(fmt.Sprintf("已加载 %d 首", len(group.Results.Songs))).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					label := "加载更多"
					if online.paging[group.ID] {
						label = "正在加载…"
					} else if group.Error != "" {
						label = "重试"
					}
					ui.Button(label).Style(flatControl()).Disabled(online.paging[group.ID]).OnClick(func() { loadMore(group) })
				})
			}})
		}
	}
	return rows
}

type dockTab struct {
	path, label string
	icon        *ui.SVG
}

var dockTabs = []dockTab{
	{"/explore", "探索", playbackIcon("M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20z M16.5 7.5l-2.9 6.1-6.1 2.9 2.9-6.1z")},
	{"/", "曲库", playbackIcon("M3 4h3v16H3z M8 4h3v16H8z M14 5l3-1 5 15-3 1z")},
	{"/mine", "我的", playbackIcon("M12 3a5 5 0 1 0 0 10 5 5 0 0 0 0-10z M3 21a9 9 0 0 1 18 0z")},
}

var dockSearchIcon = playbackIcon("M10 3a7 7 0 1 0 4.8 12.1l5 5 1.4-1.4-5-5A7 7 0 0 0 10 3zm0 2a5 5 0 1 1 0 10 5 5 0 0 1 0-10z")
var dockSelectionMotion = ui.Animate(&ui.Transition{Pose: true,
	Animation: ui.Animation{Spring: ui.SpringOptions{Stiffness: 520, Damping: 39}}})

func bottomNavigation(router *ui.Router, libraryQuery func() string) {
	active := ui.NewMemo(func() string {
		switch path := router.Path(); path {
		case "/", "/albums", "/artists":
			return "/"
		case "/explore", "/mine", "/search":
			return path
		default:
			return ""
		}
	})
	ui.DynamicOn(func() bool { return active.Get() != "" }, func(visible bool) {
		if !visible {
			return
		}
		view := ui.Current()
		ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 18), s.Align(s.Center), s.Gap(8)).Children(func() {
			dock := ui.Box().Style(s.Width(0), s.Grow(1), s.Height(56), s.Padding(4),
				s.Radius(28), s.Background(s.Palette.Surface), dockShadow)
			selected := func() int {
				path := active.Get()
				return slices.IndexFunc(dockTabs, func(tab dockTab) bool { return tab.path == path })
			}
			dock.Children(func() {
				tabs := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(2), s.Align(s.Center))
				width := tabs.Size()
				itemWidth := func() float32 { return max(0, width.Get().Width-4) / 3 }
				tabs.Children(func() {
					ui.Box().Hidden(func() bool { return selected() < 0 }).
						Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(itemWidth), s.Height(48), s.Radius(24),
							s.X(func() float32 { return float32(max(0, selected())) * (itemWidth() + 2) }), dockSelectionMotion,
							s.Background(func() s.Color { return view.Theme().Resolve(s.Palette.Accent).Alpha(.15) }))
					for _, tab := range dockTabs {
						onTab := func() bool { return tab.path == active.Get() }
						color := func() s.Color {
							if onTab() {
								return s.Palette.Accent
							}
							return s.Palette.Text
						}
						ui.Button("").Label(tab.label).Checked(onTab).
							Style(flatControl(), s.Width(0), s.Grow(1), s.Height(48), s.Padding(0), s.Radius(24),
								s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center), s.Gap(1)).
							OnClick(func() {
								if !onTab() {
									router.Replace(tab.path)
								}
							}).Children(func() {
							ui.Icon(tab.icon).Style(s.FontSize(24), s.TextColor(color))
							ui.Text(tab.label).Style(s.FontSize(11), s.TextColor(color), s.SingleLine(true))
						})
					}
				})
			})
			searching := func() bool { return active.Get() == "/search" }
			ui.Button("").Label("搜索").Checked(searching).
				Style(flatControl(), s.Size(56), s.Shrink(0), s.Padding(0), s.Radius(28), s.Align(s.Center), s.Justify(s.Center),
					s.Background(func() s.Color {
						if searching() {
							theme := view.Theme()
							return theme.Accent.Alpha(.15).Over(theme.Surface)
						}
						return s.Palette.Surface
					}), dockShadow).OnClick(func() {
				if searching() {
					return
				}
				target := "/search"
				if router.Path() == "/" {
					if keyword := strings.TrimSpace(libraryQuery()); keyword != "" {
						target += "?keyword=" + url.QueryEscape(keyword)
					}
				}
				router.Push(target)
			}).Children(func() {
				ui.Icon(dockSearchIcon).Style(s.FontSize(24), s.TextColor(func() s.Color {
					if searching() {
						return s.Palette.Accent
					}
					return s.Palette.Text
				}))
			})
		})
	})
}
