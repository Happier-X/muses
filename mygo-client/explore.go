package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type searchPlatform struct {
	ID, Name, Error string
	term            string
	LoadedPage      int
	Results         searchPage
}

type groupedSearchResults struct {
	platforms []searchPlatform
	err       string
	loading   bool
	paging    map[string]bool
	liked     func(string) bool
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
	options searchQualityOptions
	scroll  *ui.ScrollState
	retry   func()
	save    func(string)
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

func (v *screen) onlineSearchScreen(router *ui.Router, route *ui.Route, scroll *ui.ScrollState, focusSearch *ui.Signal[bool]) {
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
	filterScroll := ui.NewScrollState()
	qualityScroll := ui.NewScrollState()
	ui.Row().Style(s.Width(s.Fill), s.Height(52), s.Shrink(0), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.DynamicOn(router.CanGoBack, func(canGoBack bool) {
			if canGoBack {
				mediaButton(func() string { return "返回" }, func() *ui.SVG { return backIcon }, 40, 22, func() bool { return false }, router.Back)
			}
		})
		ui.Text("搜索").Style(s.FontSize(20), s.FontWeight(s.Semibold))
	})
	ui.DynamicOn(func() bool { return router.Path() == "/search" }, func(visible bool) {
		if !visible {
			return
		}
		view := ui.Current()
		routeContext, stopRoute := context.WithCancel(context.Background())
		pagesContext, stopPages := context.WithCancel(routeContext)
		ui.OnCleanup(stopRoute)
		emptyKeyword := ui.NewSignal(false)
		refreshing := ui.NewSignal(lyrics.Peek() && loading.Peek())
		refreshRevision := ui.NewSignal(0)
		endRefresh := func() {
			refreshRevision.Set(0)
			refreshing.Set(false)
		}

		platformCatalog := loadExploreSection(func() int { return 0 }, "", func(ctx context.Context, _ bool) ([]searchPlatform, string, error) {
			return catalogPlatforms(), "", nil
		})
		qualityOptions := ui.NewSignalFunc(searchQualityOptions{}, nil)
		qualityRevision := ui.NewSignal(0)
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
				var err error
				options, err = readLxQualityOptions(request)
				options.err = message(err)
			}
			return options, nil
		})
		ui.WatchFunc(availableQualities.Get, func(options, _ searchQualityOptions) { qualityOptions.Set(options) }, nil)
		likedOnline := v.onlineLikedSongs(func() string {
			var ids []string
			for _, group := range groups.Get() {
				if group.Results.PageID != "" && len(group.Results.Songs) > 0 {
					ids = append(ids, group.Results.PageID)
				}
			}
			return strings.Join(ids, ",")
		})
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
			emptyKeyword.Set(false)
			loading.Set(keyword != "")
			if lyrics.Peek() {
				refreshing.Set(keyword != "")
			}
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
			keyword := strings.TrimSpace(query.Peek())
			emptyKeyword.Set(keyword == "")
			if keyword != "" {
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
			field := ui.SearchField(query).Placeholder(func() string {
				if lyrics.Get() {
					return "输入记得的一句歌词"
				}
				return "搜索曲库或在线"
			}).OnSubmit(submit).Label("搜索关键词").Style(s.Grow(1), s.Width(0), s.Height(44),
				s.Background(s.Palette.Surface), s.BorderWidth(0), s.Radius(22), s.FontSize(16))
			ui.Watch(focusSearch.Get, func(focus, _ bool) {
				if focus {
					field.Focus()
					focusSearch.Set(false)
				}
			})
			mediaButton(func() string { return "搜索" }, func() *ui.SVG { return dockSearchIcon }, 40, 22,
				func() bool { return false }, submit)
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(0, 16)).Children(func() {
			for index, label := range []string{"综合", "歌词"} {
				isLyrics := index == 1
				searchPill(label, func() bool { return lyrics.Get() == isLyrics }, func() bool { return false }, func() {
					if lyrics.Get() == isLyrics {
						return
					}
					lyrics.Set(isLyrics)
					endRefresh()
					start(submitted.Peek().Keyword)
				})
			}
		})
		ui.DynamicOn(emptyKeyword.Get, func(visible bool) {
			if !visible {
				return
			}
			ui.Box().Style(s.Width(s.Fill), s.Padding(6, 16)).Children(func() {
				ui.Button("").Label("关闭提示：请输入搜索关键词").
					Style(flatControl(), s.Width(s.Fill), s.MinHeight(40), s.Padding(8, 12), s.Radius(12), s.Background(s.Palette.Surface)).
					OnClick(func() { emptyKeyword.Set(false) }).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text("请输入搜索关键词").Style(s.Grow(1))
						ui.Text("×").Style(s.FontSize(16))
					})
				})
			})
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
				page, albums, artists, err := searchLibrary(request, params.keyword)
				if err != nil {
					data.err = message(err)
				} else {
					data.Results, data.Albums, data.Artists = page, albums, artists
				}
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
			if params.Lyrics {
				page, err := searchLibraryLyrics(request, params.Keyword)
				if err != nil {
					data.err = message(err)
				} else {
					data.page = page
				}
			} else {
				var err error
				data.groups, err = searchProviders(request, params.Keyword, catalogPlatforms(), fetchProviderPage)
				data.err = message(err)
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
			if data.request.Lyrics {
				endRefresh()
			}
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
				data, err := searchNextPage(request, fetchProviderPage, keyword, group)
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
		type searchView uint8
		const (
			searchPrompt searchView = iota
			searchLyricsPlaceholder
			searchResults
		)
		ui.DynamicOn(func() searchView {
			if searchedKeyword.Get() == "" {
				return searchPrompt
			}
			if lyrics.Get() && (loading.Get() || status.Get() != "" || len(page.Get().Songs) == 0) {
				return searchLyricsPlaceholder
			}
			return searchResults
		}, func(mode searchView) {
			switch mode {
			case searchPrompt:
				ui.Box().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Align(s.Center), s.Justify(s.Center),
					s.Padding(0, 16)).Children(func() {
					ui.Text(func() string {
						if lyrics.Get() {
							return "输入一句歌词，找到曲库里的歌"
						}
						return "空空如也~"
					}).Style(s.TextAlign(s.Center), s.TextColor(s.Palette.TextMuted))
				})
				return
			case searchLyricsPlaceholder:
				refreshablePlaceholder(refreshing, refresh, func() string {
					switch {
					case loading.Get():
						return ""
					case page.Get().SongsWithLyrics == 0:
						return "曲库中还没有可搜索的歌词"
					default:
						return "没有找到匹配的歌词"
					}
				}, status.Get)
				return
			}
			rows := func() []searchResultRow {
				errText := status.Get()
				if lyrics.Get() {
					return v.lyricSearchRows(page.Get())
				}
				library := libraryResults.Get()
				online := groupedSearchResults{platforms: groups.Get(), err: errText, loading: loading.Get(),
					paging: paging.Get(), liked: likedOnline}
				if online.loading {
					online.platforms = platformCatalog.Get().items
				}
				quality := searchQualityControls{
					options: qualityOptions.Get(),
					scroll:  qualityScroll,
					retry: func() {
						qualityOptions.Set(searchQualityOptions{})
						qualityRevision.Set(qualityRevision.Get() + 1)
					},
					save: func(key string) {
						v.savePlaybackSetting("quality", key)
					},
				}
				return v.combinedSearchRows(router, library, library.request != libraryRequest.Get(),
					online, quality, filterScroll, platform, loadMore)
			}
			list := ui.List(rows, func(row searchResultRow) string { return row.key }, func(row searchResultRow, _ ui.ListRow) {
				row.show()
			}).EstimatedRowHeight(songRowHeight).Overscan(6).KeepOffset(func() bool { return scroll.Y() <= 0 }).
				Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, 12), dockListPadding(8))
			list.TrackScroll(scroll).PullToRefresh(refreshing, refresh)
		})
	})
}

func (v *screen) lyricSearchRows(page searchPage) []searchResultRow {
	rows := []searchResultRow{{"lyric-count", func() {
		ui.Textf("歌词 · %d 首", len(page.Songs)).
			Style(s.Width(s.Fill), s.Padding(8, 12, 4), s.FontSize(17), s.FontWeight(s.Semibold))
	}}}
	for _, track := range page.Songs {
		rows = append(rows, searchResultRow{"lyrics-" + track.ID, func() {
			v.searchSongRow(page, track, "lyrics", "", func() bool { return true })
		}})
	}
	return rows
}

func searchPill(label string, selected, disabled func() bool, onClick func()) {
	ui.Button(label).Checked(selected).Disabled(disabled).Style(flatControl(), s.Height(34), s.Shrink(0),
		s.Padding(0, 14), s.Radius(17), s.FontSize(13), s.TextColor(func() s.Color {
			if selected() {
				return s.Palette.AccentText
			}
			return s.Palette.Text
		}), s.Background(func() s.Color {
			if selected() {
				return s.Palette.Accent
			}
			return s.Palette.Surface
		}), s.Hover(s.Opacity(.88)), s.Pressed(s.Opacity(.78))).OnClick(onClick)
}

func (v *screen) searchSongRow(page searchPage, track song, scope, platform string, liked func() bool) {
	action := command{path: "/player/play", body: map[string]string{"songId": track.ID, "scope": scope, "pageId": page.PageID}}
	ui.Column().Style(s.Width(s.Fill), s.PaddingBottom(2)).Children(func() {
		appearance := s.Of(s.Width(s.Fill), s.Height(songRowHeight), s.Align(s.Center))
		if scope != "lyrics" {
			appearance = s.Of(appearance, s.Background(s.Palette.Surface), s.Radius(16), s.PaddingRight(4))
		}
		ui.Row().Style(appearance).Children(func() {
			ui.Column().Style(s.Width(0), s.Grow(1)).Children(func() {
				subtitle := track.subtitle()
				if scope == "search" {
					var parts []string
					for _, part := range []string{platform, track.Artist, track.Album} {
						if strings.TrimSpace(part) != "" {
							parts = append(parts, part)
						}
					}
					subtitle = strings.Join(parts, " · ")
				}
				trailingText := ""
				if scope == "library-search" {
					trailingText = "播放"
				}
				v.songRowWithDetails(track, subtitle, action, func() bool { return v.playerStatus().SongID == track.ID },
					scope == "search", liked, trailingText)
			})
			if scope == "search" {
				v.songActionButton(songActions{track: track, onlineSearch: true})
			}
		})
		if snippet, ok := page.LyricSnippets[track.ID]; ok {
			ui.Button("").Label(snippet.Before+snippet.Matched+snippet.After).
				Disabled(v.busy.Get).OnClick(func() { v.send(action) }).
				Style(flatControl(), s.Width(s.Fill), s.MinHeight(24), s.Padding(0, 12, 8, 68)).Children(func() {
				ui.RichText(func() {
					ui.Text(snippet.Before)
					ui.Text(snippet.Matched).Style(s.TextColor(s.Palette.Accent))
					ui.Text(snippet.After)
				}).Style(s.Width(s.Fill), s.FontSize(12), s.LineHeight(16.0/12), s.MaxLines(2), s.TextColor(s.Palette.TextMuted))
			})
		}
	})
}

func (v *screen) combinedSearchRows(router *ui.Router,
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
				searchCollectionRow(item, field == "artistId", func() {
					router.Push((collectionSelection{field: field, id: item.ID, title: item.label()}).location())
				})
			}})
		}
	}
	addTitle("曲库")
	switch {
	case localLoading:
		rows = append(rows, searchResultRow{"local-loading", func() {
			ui.Spinner().Label("正在搜索曲库").Style(s.Size(18))
		}})
	case library.err != "":
		addMessage("local-status", library.err)
	default:
		if len(library.Results.Songs) > 0 {
			addTitle("歌曲")
			for _, track := range library.Results.Songs {
				rows = append(rows, searchResultRow{"library-" + track.ID, func() {
					v.searchSongRow(library.Results, track, "library-search", "", func() bool { return true })
				}})
			}
		}
		addCollections("专辑", "albumId", library.Albums)
		addCollections("艺术家", "artistId", library.Artists)
		if len(library.Results.Songs)+len(library.Albums)+len(library.Artists) == 0 {
			addMessage("local-status", "空空如也~")
		}
	}
	addTitle("在线")
	if online.err != "" {
		addMessage("online-status", online.err)
	} else if online.loading && len(online.platforms) == 0 {
		rows = append(rows, searchResultRow{"online-loading", func() {
			ui.Spinner().Label("正在搜索在线音源").Style(s.Size(18))
		}})
	}
	active := platform.Get()
	if active != "" && !slices.ContainsFunc(online.platforms, func(group searchPlatform) bool { return group.ID == active }) {
		active = ""
	}
	if len(online.platforms) > 1 {
		rows = append(rows, searchResultRow{"online-filters", func() {
			ui.Row().Scrollbars(false).Style(s.Width(s.Fill), s.Height(44), s.Align(s.Center), s.Overflow(s.ScrollX), s.Padding(0, 12), s.Gap(8)).Children(func() {
				chip := func(id, label string) {
					searchPill(label, func() bool { return id == active }, func() bool { return false }, func() { platform.Set(id) })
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
		rows = append(rows, searchResultRow{"online-qualities", func() { v.searchQualityRow(quality) }})
	}
	if !online.loading && online.err == "" && !slices.ContainsFunc(online.platforms, func(group searchPlatform) bool {
		return len(group.Results.Songs) > 0
	}) {
		addMessage("online-empty", "空空如也~")
	}
	for _, group := range online.platforms {
		if active != "" && active != group.ID {
			continue
		}
		rows = append(rows, searchResultRow{"platform-" + group.ID, func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(6, 12, 2), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(group.Name).Style(s.FontSize(14), s.FontWeight(s.Medium), s.Shrink(0))
				if online.loading {
					ui.Spinner().Label("正在搜索" + group.Name).Style(s.Size(13))
				} else if group.Error != "" {
					ui.Text(group.Error).Style(s.Width(0), s.Grow(1), s.FontSize(12), s.TextColor(s.Palette.Danger), s.SingleLine(true))
				} else if count := len(group.Results.Songs); count > 0 {
					ui.Textf("%d 首", count).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
			})
		}})
		for _, track := range group.Results.Songs {
			rows = append(rows, searchResultRow{"online-" + group.ID + "-" + track.ID, func() {
				v.searchSongRow(group.Results, track, "search", group.Name, func() bool { return online.liked(track.ID) })
			}})
		}
		if group.Results.HasMore {
			rows = append(rows, searchResultRow{"online-more-" + group.ID, func() {
				ui.Row().Style(s.Width(s.Fill), s.MinHeight(36), s.Align(s.Center), s.Justify(s.Center), s.Padding(4, 12)).Children(func() {
					if online.paging[group.ID] {
						ui.Spinner().Label("正在加载更多歌曲").Style(s.Size(18))
						return
					}
					ui.Button("加载更多").Style(flatControl(), s.FontSize(13), s.TextColor(s.Palette.Accent)).OnClick(func() { loadMore(group) })
				})
			}})
		}
	}
	return rows
}

// 音质和错误只影响这一行，不让整份搜索结果订阅播放偏好。
func (v *screen) searchQualityRow(quality searchQualityControls) {
	active := ui.NewMemo(func() string {
		if key := v.preferences.Get().Quality; key != "" {
			return key
		}
		return quality.options.Quality
	})
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Scrollbars(false).Style(s.Width(s.Fill), s.Height(44), s.Align(s.Center), s.Overflow(s.ScrollX), s.Padding(0, 12), s.Gap(8)).Children(func() {
			ui.Text("音质").Style(s.Shrink(0), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			for _, option := range quality.options.Qualities {
				searchPill(option.Label, func() bool { return option.Key == active.Get() }, v.settingsBusy.Get, func() {
					if option.Key != active.Get() {
						quality.save(option.Key)
					}
				})
			}
		}).TrackScroll(quality.scroll)
		ui.Show(func() bool {
			key := active.Get()
			return slices.ContainsFunc(quality.options.Qualities, func(option searchQualityOption) bool {
				return option.Key == key && option.HighTier
			})
		}, func() {
			chartMessage("高音质档取决于音源脚本能力，部分加密格式或编码可能无法播放。")
		})
		ui.DynamicOn(v.settingsError.Get, func(failure playbackSettingsFailure) {
			if failure.key != "quality" {
				return
			}
			chartMessage(failure.message)
			if failure.reload {
				ui.Button("重新读取播放设置").Style(flatControl()).OnClick(v.reloadPlaybackSettings)
			}
		})
	})
}

func searchCollectionRow(item collection, artist bool, open func()) {
	subtitle := item.Artist
	detail := fmt.Sprintf("%d 首", item.SongCount)
	if artist {
		subtitle, detail = item.cardSubtitle(), "查看"
	}
	ui.Box().Style(s.Width(s.Fill), s.PaddingBottom(2)).Children(func() {
		ui.Button("").Label(item.label()+"，"+detail).OnClick(open).
			Style(flatControl(), s.Width(s.Fill), s.MinHeight(56), s.Padding(10, 12), s.Radius(16), s.Background(s.Palette.Surface)).
			Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(2)).Children(func() {
						ui.Text(item.cardTitle()).Style(s.FontSize(15), s.SingleLine(true))
						if subtitle != "" {
							ui.Text(subtitle).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
						}
					})
					ui.Text(detail).Style(s.Shrink(0), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})
	})
}

type dockTab struct {
	path, label string
	icon        *ui.SVG
}

var dockTabs = []dockTab{
	{"/explore", "首页", playbackIcon("M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20z M16.5 7.5l-2.9 6.1-6.1 2.9 2.9-6.1z")},
	{"/", "曲库", titleMusicIcon},
	{"/mine", "我的", playbackIcon("M12 3a5 5 0 1 0 0 10 5 5 0 0 0 0-10z M3 21a9 9 0 0 1 18 0z")},
}

var dockSearchIcon = playbackIcon("M10 3a7 7 0 1 0 4.8 12.1l5 5 1.4-1.4-5-5A7 7 0 0 0 10 3zm0 2a5 5 0 1 1 0 10 5 5 0 0 1 0-10z")
var dockSelectionMotion = ui.Animate(&ui.Transition{Pose: true,
	Animation: ui.Animation{Spring: ui.SpringOptions{Stiffness: 520, Damping: 39}}})

func bottomNavigation(router *ui.Router, navigate func(string)) {
	active := ui.NewMemo(func() string { return dockSection(router.Path()) })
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
								if router.Path() != tab.path {
									navigate(tab.path)
								}
							}).Children(func() {
							ui.Icon(tab.icon).Style(s.FontSize(24), s.TextColor(color))
							ui.Text(tab.label).Style(s.FontSize(11), s.TextColor(color), s.SingleLine(true))
						})
					}
				})
			})
			dockSearchButton(router, navigate)
		})
	})
}
