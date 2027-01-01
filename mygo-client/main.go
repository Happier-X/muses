package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	metasearch "muses/mygo-client/internal/metadata"
	"runtime"
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func main() {
	mygo.App.SetName("Muses")
	var playbackDone <-chan struct{}
	var navigationSnapshot dockSnapshot
	if runtime.GOOS == "android" {
		mygo.App.OnMemoryWarning(func() {
			artworkMemoryCache.clear()
			mobilePreviews.clear()
			clearLyricSearchIndex()
			metasearch.ClearLyricMemos()
		})
		mygo.App.OnSaveState(func() []byte {
			data, _ := json.Marshal(navigationSnapshot)
			return data
		})
	}
	mygo.App.WhenReady(func() {
		if runtime.GOOS == "android" {
			navigationSnapshot = decodeDockSnapshot(mygo.App.RestoredState())
		}
		var window *mygo.Window
		var active *screen
		install := func() {
			if window != nil && active != nil {
				installDesktopControls(window, active)
				active = nil
			}
		}
		options := mygo.WindowOptions{Title: "Muses", Width: 760, Height: 680, MinWidth: 340, MinHeight: 400}
		if runtime.GOOS == "windows" {
			options.Width, options.Height, options.Frameless = 1280, 800, true
			options.Position = &mygo.Point{X: 100, Y: 100}
		}
		options.Content = ui.View(func() {
			playbackDone = view(func() *mygo.Window { return window }, &navigationSnapshot, func(v *screen) {
				active = v
				install()
			})
		})
		window = mygo.NewWindow(options)
		install()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	if playbackDone != nil {
		// 让播放协程在进程退出前完成最后一次听歌时长写入。
		select {
		case <-playbackDone:
		case <-time.After(3 * time.Second):
		}
	}
	installUpdateOnExit()
}

type screen struct {
	window                                  func() *mygo.Window
	windowMaximized                         *ui.Signal[bool]
	songs                                   *ui.Signal[*library]
	libraryPreview                          *ui.Signal[*library]
	player                                  *ui.Signal[state]
	statusView                              func() playerStatus
	trackView                               func() song
	preferences                             *ui.Signal[playbackSettings]
	settingsBusy                            *ui.Signal[bool]
	settingsError                           *ui.Signal[playbackSettingsFailure]
	settingsRevision                        uint64
	settingsPost                            func(func())
	startupUpdate                           *ui.Signal[*appUpdateInfo]
	songMenu                                *ui.Signal[*songActions]
	favoritesRevision                       *ui.Signal[int]
	sourceRemoval                           *ui.Signal[string]
	queueAdded                              map[string]song
	viewContext                             context.Context
	lastSyncSeen                            int64
	pendingSettingsSync                     *ui.Signal[int64]
	libraryError, playerError, commandError *ui.Signal[string]
	busy                                    *ui.Signal[bool]
	trackCommandPending                     *ui.Signal[bool]
	nativeOpening                           *ui.Signal[bool]
	requests                                chan command
	reload                                  chan struct{}
	onPlayback                              func(state)
	openPlaybackSettings                    func()
	navigationSnapshot                      *dockSnapshot
	lyricsVisible                           *ui.Signal[bool]
	onLyricsVisible                         func(bool)
}

func (v *screen) send(cmd command) {
	if v.busy.Get() {
		return
	}
	v.busy.Set(true)
	switch cmd.path {
	case "/player/play", "/player/next", "/player/previous", "/player/queue-play":
		v.trackCommandPending.Set(true)
	}
	v.requests <- cmd
}

func (v *screen) playbackLoading() bool {
	player := v.playerStatus()
	return (v.trackCommandPending != nil && v.trackCommandPending.Get()) ||
		(v.nativeOpening != nil && v.nativeOpening.Get()) || (player.SongID != "" && player.IsBuffering)
}

func message(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}

// 曲库读取与播放命令独立执行。容量为一的刷新队列合并扫描和标签更新，
// 一次只读取一个快照，保证主线程按顺序接收结果。
func (v *screen) runLibrary(ctx context.Context, post func(func()), load func(context.Context, *library) error) {
	v.runLibraryWithSettings(ctx, post, load, readPlaybackSettings)
}

func (v *screen) runLibraryWithSettings(ctx context.Context, post func(func()), load func(context.Context, *library) error, read func(context.Context, *playbackSettings) error) {
	loadedPreferences := false
	for ctx.Err() == nil {
		request, cancel := context.WithTimeout(ctx, 35*time.Second)
		var data library
		err := load(request, &data)
		cancel()
		post(func() {
			if ctx.Err() != nil {
				return
			}
			v.libraryError.Set(message(err))
			if v.libraryPreview != nil {
				v.libraryPreview.Set(nil)
			}
			if err == nil {
				v.songs.Set(&data)
			}
		})
		// 曲库可用后立即交给界面，首次读取偏好失败时在下次刷新重试。
		if err == nil && !loadedPreferences && ctx.Err() == nil {
			var prefs playbackSettings
			request, stop := context.WithTimeout(ctx, 4*time.Second)
			loadedPreferences = read(request, &prefs) == nil
			stop()
			if loadedPreferences {
				post(func() {
					if ctx.Err() == nil && v.preferences.Peek().Quality == "" && v.settingsRevision == 0 {
						v.preferences.Set(prefs)
					}
				})
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-v.reload:
		}
	}
}

// 轮询和播放命令仍串行执行，避免旧状态覆盖切歌结果。
func (v *screen) run(ctx context.Context, post func(func())) {
	playback := newPlayback(func() {
		post(func() {
			if ctx.Err() == nil {
				v.nativeOpening.Set(true)
			}
		})
	})
	defer playback.finish()
	v.runPlayback(ctx, post, playback.request)
}

// 只在播放端确认成功后保留补充信息。队列中同一首歌可能出现多次。
func (v *screen) syncQueueAdded(queue []string, added *song) {
	if added == nil && (len(v.queueAdded) == 0 || slices.Equal(v.player.Peek().Queue, queue)) {
		return
	}
	if len(queue) == 0 {
		v.queueAdded = nil
		return
	}
	keep := make(map[string]bool, len(v.queueAdded))
	for _, id := range queue {
		if added != nil && id == added.ID {
			if v.queueAdded == nil {
				v.queueAdded = make(map[string]song)
			}
			v.queueAdded[id] = *added
			added = nil
		}
		if _, ok := v.queueAdded[id]; ok {
			keep[id] = true
		}
		if added == nil && len(keep) == len(v.queueAdded) {
			return
		}
	}
	for id := range v.queueAdded {
		if !keep[id] {
			delete(v.queueAdded, id)
		}
	}
}

func (v *screen) runPlayback(ctx context.Context, post func(func()), request func(context.Context, command, *state) error) {
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	cmd := command{path: "/player/state"}
	for first := true; ctx.Err() == nil; first = false {
		current, initial := cmd, first
		timeout := 15 * time.Second
		if current.path == "/player/source-remove" {
			timeout = 2 * time.Minute
		}
		req, cancel := context.WithTimeout(ctx, timeout)
		var data state
		err := request(req, current, &data)
		cancel()
		data.SampledAt = time.Now()
		post(func() {
			if ctx.Err() != nil {
				return
			}
			if current.body != nil {
				v.commandError.Set(message(err))
			} else {
				v.playerError.Set(message(err))
			}
			if err == nil {
				v.syncQueueAdded(data.Queue, current.queueTrack)
				previousTagsRevision := v.player.Peek().TagsRevision
				v.player.Set(data)
				if data.TagsRevision != previousTagsRevision {
					select {
					case v.reload <- struct{}{}:
					default:
					}
				}
				if v.onPlayback != nil {
					v.onPlayback(data)
				}
				v.playerError.Set("")
				if current.path == "/player/source-remove" {
					v.sourceRemoval.Set(data.SourceNotice)
					select {
					case v.reload <- struct{}{}:
					default:
					}
				}
			}
			v.nativeOpening.Set(false)
			if initial || current.body != nil {
				v.trackCommandPending.Set(false)
				v.busy.Set(false)
			}
		})
		interval := time.Second
		if runtime.GOOS == "windows" && err == nil && data.SongID == "" && !data.IsPlaying && !data.IsBuffering {
			interval = 5 * time.Second
		}
		timer.Reset(interval)
		select {
		case <-ctx.Done():
			return
		case cmd = <-v.requests:
		case <-timer.C:
			cmd = command{path: "/player/state"}
		}
	}
}

func view(window func() *mygo.Window, snapshot *dockSnapshot, ready func(*screen)) <-chan struct{} {
	v := &screen{songs: ui.NewSignal[*library](nil), player: ui.NewSignalFunc(state{}, nil), libraryError: ui.NewSignal(""), playerError: ui.NewSignal(""), commandError: ui.NewSignal(""), busy: ui.NewSignal(true), requests: make(chan command, 1)}
	v.bindPlayerStatus()
	v.window = window
	v.navigationSnapshot = snapshot
	if runtime.GOOS == "windows" {
		v.windowMaximized = ui.NewSignal(false)
	}
	v.preferences = ui.NewSignalFunc(playbackSettings{Translation: true, Romanization: true, CoverContentColor: true}, nil)
	v.settingsBusy = ui.NewSignal(false)
	v.settingsError = ui.NewSignal(playbackSettingsFailure{})
	v.startupUpdate = ui.NewSignal[*appUpdateInfo](nil)
	v.songMenu = ui.NewSignal[*songActions](nil)
	v.favoritesRevision = ui.NewSignal(0)
	v.trackCommandPending = ui.NewSignal(false)
	v.nativeOpening = ui.NewSignal(false)
	v.lyricsVisible = ui.NewSignal(false)
	v.sourceRemoval = ui.NewSignal("")
	v.reload = make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	v.viewContext = ctx
	ui.OnCleanup(cancel)
	v.watchSyncedPlaybackSettings(readPlaybackSettings)
	post := ui.Current().Post
	v.settingsPost = post
	v.libraryPreview = ui.NewSignal[*library](nil)
	first := func(page []song) {
		post(func() {
			if ctx.Err() == nil && v.songs.Peek() == nil {
				v.libraryPreview.Set(&library{Songs: page})
			}
		})
	}
	go v.runLibrary(ctx, post, func(request context.Context, out *library) error {
		if first == nil {
			return loadLibrary(request, out)
		}
		err := loadLibraryPages(request, out, first)
		if err == nil {
			first = nil
		}
		return err
	})
	go v.checkStartupUpdate(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		v.run(ctx, post)
	}()
	v.content()
	ready(v)
	return done
}

func (v *screen) content() {
	ctx := ui.Current()
	theme := ui.NewMemo(func() *ui.Theme {
		base := ctx.Theme()
		if ctx.Preferences().HighContrast {
			return base
		}
		return musesTheme(base)
	})
	// 根窗口负责绘制系统栏下方，页面本身仍由框架避开安全区。
	ctx.Root().Style(s.Background(func() s.Color { return theme.Get().Background }))
	ui.Themed(theme).Style(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical)).Children(func() {
		if v.windowMaximized != nil {
			desktopTitleBar(v.window, v.windowMaximized)
		}
		ui.Box().Style(s.Width(s.Fill), s.Height(0), s.Grow(1)).Children(v.libraryShell)
	})
}

func (v *screen) libraryShell() {
	libraryScroll := ui.NewScrollState()
	librarySections := map[string]*ui.ScrollState{
		"/": libraryScroll, "/albums": ui.NewScrollState(), "/artists": ui.NewScrollState(),
	}
	localMusic := v.newLocalMusicScan()
	allSongs := func() []song {
		if data := v.songs.Get(); data != nil {
			return data.Songs
		}
		return nil
	}
	results := func() []song {
		// 仅曲库列表显示首屏，随机播放、队列和收藏始终使用完整快照。
		if v.songs.Get() == nil && v.libraryPreview != nil {
			if page := v.libraryPreview.Get(); page != nil {
				return page.Songs
			}
		}
		return allSongs()
	}
	ctx := ui.Current()
	safe := ctx.SafeArea()
	row := s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8)).Children(func() {
		startupUpdateDialog(v.startupUpdate)
		snapshot := v.navigationSnapshot
		if snapshot == nil {
			snapshot = &dockSnapshot{}
		}
		navigation := ui.NewSignal(snapshot.router())
		navigate := func(target string) {
			v.songMenu.Set(nil)
			navigation.Set(newDockRouter(target))
		}
		artwork := v.playingArtwork()
		v.desktopLyrics(artwork)
		rememberDockNavigation(snapshot, navigation)
		queueOpen := ui.NewSignal(false)
		openQueue := func() { queueOpen.Set(true) }
		playerOverlay := newPlayerOverlay()
		if runtime.GOOS == "android" {
			barStyle := ui.NewMemo(func() mygo.BarStyle {
				if ctx.Theme().Dark || playerOverlay.coversStatusBar() {
					return mygo.BarStyleLight
				}
				return mygo.BarStyleDark
			})
			ui.Effect(func() { mygo.SystemBars.SetStyle(barStyle.Get()) })
			ui.OnCleanup(func() { mygo.SystemBars.SetStyle(mygo.BarStyleAuto) })
		}
		playerOverlay.miniLyric = v.observeMiniLyrics(loadLyrics)
		v.openPlaybackSettings = func() {
			playerOverlay.close()
			router := navigation.Peek()
			if router.Path() != "/settings" {
				router.Push("/settings")
			}
		}
		v.bindPlatformNavigation()
		focusSearch := ui.NewSignal(false)
		if runtime.GOOS == "windows" {
			for i, key := range []ui.Key{ui.Key1, ui.Key2, ui.Key3} {
				ui.Shortcut(ui.Ctrl, key, func() {
					target := dockTabs[i].path
					if navigation.Peek().Path() != target {
						navigate(target)
					}
				})
			}
			ui.Shortcut(ui.Ctrl, ui.KeyF, func() {
				focusSearch.Set(true)
				if navigation.Peek().Path() != "/search" {
					navigate("/search")
				}
			})
		}
		compact := ui.NewSignal(false)
		window := ui.Current().Size()
		desktop := ui.NewMemo(func() bool { return v.windowMaximized != nil && window.Get().Width >= desktopLayoutWidth })
		canCompact := func() bool {
			return !desktop.Get() && dockSection(navigation.Get().Path()) != "" && v.playerStatus().SongID != "" && window.Get().Width >= 320
		}
		ui.Watch(func() string { return navigation.Get().Path() }, func(_, _ string) { compact.Set(false) })

		ui.Watch(canCompact, func(enabled, _ bool) {
			if !enabled {
				compact.Set(false)
			}
		})
		fusedDock := func() bool { return compact.Get() && canCompact() }
		compactProgress := ui.Spring(func() float32 {
			if fusedDock() {
				return 1
			}
			return 0
		}, ui.SpringOptions{Stiffness: 520, Damping: 40.13})
		compactIconScale := func() float32 { return 1 - .14*min(1, max(0, compactProgress.Get())) }
		ui.Row().Style(s.Grow(1), s.Height(0), s.Width(s.Fill)).Children(func() {
			ui.DynamicOn(desktop.Get, func(wide bool) {
				if wide {
					desktopNavigation(navigation, navigate)
				}
			})
			ui.DynamicOn(navigation.Get, func(router *ui.Router) {
				router.View(func(route *ui.Route) {
					page := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(10))
					page.Children(func() {
						if dockSwipePage(route.Path()) {
							dockSwipeBack(page, router, route.Path(), nil)
						}
						scroll := libraryScroll
						if path := route.Path(); dockSection(path) != "" {
							if section := librarySections[path]; section != nil {
								scroll = section
							} else {
								scroll = ui.NewScrollState()
							}
							bindDockScroll(page, func() *ui.ScrollState {
								return scroll
							}, compact, func() bool {
								return navigation.Get() == router && router.Path() == path && canCompact()
							})
						}
						if route.Match("/albums") {
							libraryHeader(router, "/albums", nil)
							v.browseCollections(router, "/albums", "albumId", localMusic, scroll)
							return
						}
						if route.Match("/artists") {
							libraryHeader(router, "/artists", nil)
							v.browseCollections(router, "/artists", "artistId", localMusic, scroll)
							return
						}
						if route.Match("/collection") {
							v.collectionDetail(router, scroll)
							return
						}
						if route.Match("/sources") {
							v.sourcesScreen(router, localMusic, scroll)
							return
						}
						if route.Match("/sources/webdav") {
							webDavEditor(router, route, scroll)
							return
						}
						if route.Match("/sources/lx") {
							lxSourceEditor(router, route, scroll)
							return
						}
						if route.Match("/online-sources") {
							onlineSourcesScreen(router, scroll)
							return
						}
						if route.Match("/history") {
							v.historyScreen(router, scroll)
							return
						}
						if route.Match("/statistics") {
							v.statisticsScreen(router, scroll)
							return
						}
						if route.Match("/downloads") {
							v.downloadsScreen(router, scroll)
							return
						}
						if route.Match("/scrape") {
							v.scrapeScreen(router, scroll, func(selection scrapeReviewSelection) {
								router.Push(selection.location())
							})
							return
						}
						if route.Match("/scrape-review") {
							v.singleScrapeReview(page, router, scroll)
							return
						}
						if route.Match("/mine") {
							mineScreen(router, scroll)
							return
						}
						if route.Match("/settings") {
							v.settingsScreen(router, scroll)
							return
						}
						if route.Match("/webdav-sync") {
							v.webdavSyncScreen(router, scroll)
							return
						}
						if route.Match("/explore") {
							exploreLanding(router, scroll)
							return
						}
						if route.Match("/recommendations") {
							v.recommendationScreen(router, scroll)
							return
						}
						if route.Match("/recommendation-settings") {
							recommendationSettings(router, scroll)
							return
						}
						if route.Match("/charts") {
							chartCatalog(router, scroll)
							return
						}
						if route.Match("/search") {
							v.onlineSearchScreen(router, route, scroll, focusSearch)
							return
						}
						if route.Match("/chart") {
							v.exploreCollectionScreen(router, scroll)
							return
						}
						if route.Match("/favorites") {
							v.favoritesScreen(router, scroll)
							return
						}
						libraryHeader(router, "/", nil)
						ui.DynamicOn(func() bool { return len(results()) > 0 }, func(hasSongs bool) {
							if !hasSongs {
								return
							}
							ui.Row().Style(row, s.Height(40), s.Padding(0, 16)).Children(func() {
								count := func() string {
									if v.songs.Get() == nil {
										return "正在加载…"
									}
									return fmt.Sprint(len(allSongs()))
								}
								v.shuffleSongsButton(allSongs, count, collectionSelection{})
							})
						})
						ui.Dynamic(func() {
							if err := v.libraryError.Get(); err != "" {
								ui.Text(err).Style(s.MaxLines(2))
							}
						})
						ui.DynamicOn(func() bool { return v.songs.Get() != nil && len(results()) == 0 }, func(empty bool) {
							if empty {
								libraryRefreshPlaceholder(func() string { return "空空如也~" }, localMusic.bindRefresh)
							} else {
								v.librarySongsList(results, func(id string) any {
									return map[string]string{"songId": id}
								}, libraryScroll, localMusic.bindRefresh, func() float32 {
									if desktop.Get() {
										return 0
									}
									return dockVisibleInset(fusedDock(), safe.Get().Bottom)
								})
							}
						})
					})
				}).Style(s.Height(s.Fill), s.Width(0), s.Grow(1))
			})
		})
		view := ui.Current()
		ui.Watch(func() string {
			for _, msg := range []string{v.playerError.Get(), v.commandError.Get(), v.playerStatus().PlaybackError} {
				if msg != "" {
					return msg
				}
			}
			return ""
		}, func(msg, _ string) {
			if msg != "" {
				view.Toast(msg)
			}
		})
		ui.DynamicOn(desktop.Get, func(wide bool) {
			if wide {
				v.miniPlayerBar(artwork, openQueue, miniDesktop, playerOverlay, false)
				return
			}
			ui.DynamicOn(navigation.Get, func(router *ui.Router) {
				ui.DynamicOn(func() bool { return dockRoute(router.Path()) != "" }, func(floating bool) {
					dock := ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.PaddingBottom(func() float32 { return safe.Get().Bottom + 8 }))
					if floating {
						dock.Style(s.Position(s.Absolute), s.Left(0), s.Bottom(0))
					}
					dock.Children(func() {
						ui.DynamicOn(fusedDock, func(fused bool) {
							ui.Column().Style(s.Width(s.Fill), dockLayoutMotion, s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0))).Children(func() {
								if fused {
									v.compactPlayerDock(router, navigate, artwork, playerOverlay, compactIconScale, func() { compact.Set(false) })
									return
								}
								v.miniPlayer(artwork, openQueue, playerOverlay)
								bottomNavigation(router, navigate)
							})
						})
					})
				})
			})
		})
		v.immersivePlayer(artwork, openQueue, playerOverlay)
		v.queueSheet(queueOpen)
		ui.DynamicOn(navigation.Get, v.songActionsSheet)
		downloadDuplicateDialog()
	})
}

func (v *screen) playPauseLabel() string {
	if v.playerStatus().IsPlaying {
		return "暂停"
	}
	return "继续"
}

func (v *screen) playPauseIcon() *ui.SVG {
	if v.playerStatus().IsPlaying {
		return pauseIcon
	}
	return playIcon
}

func (v *screen) songRowWithDetails(track song, subtitle string, action command, current func() bool, onlineResult bool, liked func() bool, trailingText string) {
	v.songRowButton(track, subtitle, func() { v.send(action) }, current, onlineResult, liked, trailingText)
}

func (v *screen) songRowButton(track song, subtitle string, onPlay func(), current func() bool, onlineResult bool, liked func() bool, trailingText string) {
	playing := ui.NewMemo(func() bool {
		player := v.playerStatus()
		return player.SongID == track.ID && player.IsPlaying && current()
	})
	label := func() string {
		if liked() {
			return track.label() + "，我喜欢"
		}
		return track.label()
	}
	ui.Button("").Label(label).Disabled(v.busy.Get).OnClick(onPlay).
		Style(flatControl(), s.Width(s.Fill), s.Height(64), s.Padding(10, 12), s.Radius(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			coverID := ""
			if track.HasCover {
				coverID = track.ID
			}
			coverTile(coverID, 44, 8, "♪")
			colorFor := func(color s.Color) func() s.Color {
				return func() s.Color {
					if current() {
						return s.Palette.Accent
					}
					return color
				}
			}
			ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(2)).Children(func() {
				title := track.Title
				if title == "" {
					title = track.ID
				}
				if track.PerformanceLabel != "" {
					songTitleWithPerformance(title, track.PerformanceLabel, colorFor(s.Palette.Text), playing.Get)
				} else {
					songRowText(title, 15, 20, colorFor(s.Palette.Text), playing.Get, s.Width(s.Fill))
				}
				ui.DynamicOn(liked, func(isLiked bool) {
					if track.QualityLabel != "" || isLiked {
						songSubtitleWithBadges(subtitle, track.QualityLabel, colorFor(s.Palette.TextMuted), playing.Get, isLiked)
					} else if subtitle != "" {
						songRowText(subtitle, 12, 16, colorFor(s.Palette.TextMuted), playing.Get, s.Width(s.Fill))
					}
				})
			})
			if onlineResult {
				duration := "--:--"
				if track.DurationMs > 0 {
					duration = clock(track.DurationMs)
				}
				ui.Text(duration).Style(s.Shrink(0), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Icon(playIcon).Style(s.Shrink(0), s.FontSize(17), s.TextColor(s.Palette.Accent))
			} else if trailingText != "" {
				ui.Text(trailingText).Style(s.Shrink(0), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}
		})
	})
}
