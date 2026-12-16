package main

import (
	"context"
	"fmt"
	"log"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func main() {
	mygo.App.SetName("Muses")
	var playbackDone <-chan struct{}
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{Title: "Muses · 曲库", Width: 760, Height: 680, MinWidth: 340, MinHeight: 400, Content: ui.View(func() {
			playbackDone = view()
		})})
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
}

type screen struct {
	songs                                   *ui.Signal[*library]
	player                                  *ui.Signal[state]
	preferences                             *ui.Signal[playbackSettings]
	settingsBusy                            *ui.Signal[bool]
	settingsError                           *ui.Signal[string]
	startupUpdate                           *ui.Signal[*appUpdateInfo]
	queueSong                               *ui.Signal[*song]
	favoritesRevision                       *ui.Signal[int]
	queueAdded                              map[string]song
	viewContext                             context.Context
	lastSyncSeen                            int64
	libraryError, playerError, commandError *ui.Signal[string]
	busy                                    *ui.Signal[bool]
	requests                                chan command
	reload                                  chan struct{}
}

func (v *screen) send(cmd command) {
	if v.busy.Get() {
		return
	}
	v.busy.Set(true)
	v.requests <- cmd
}

func message(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}

// 单一工作协程串行处理轮询和操作，避免旧状态覆盖切歌结果。
func (v *screen) run(ctx context.Context) {
	playback := newPlayback()
	defer playback.finish()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	cmd := command{path: "/library/songs"}
	backgroundRefresh := false
	loadedPreferences := false
	startedUpdateCheck := false
	for {
		if ctx.Err() != nil {
			return
		}
		current := cmd
		background := backgroundRefresh
		backgroundRefresh = false
		timeout := 15 * time.Second
		if current.path == "/library/songs" {
			timeout = 35 * time.Second
		}
		request, cancel := context.WithTimeout(ctx, timeout)
		if current.path == "/library/songs" {
			var data library
			err := call(request, current.path, nil, &data)
			if err == nil && !startedUpdateCheck {
				startedUpdateCheck = true
				go v.checkStartupUpdate(ctx)
			}
			var preferences *playbackSettings
			if err == nil && !loadedPreferences {
				var prefs playbackSettings
				preferenceRequest, stop := context.WithTimeout(ctx, 4*time.Second)
				if call(preferenceRequest, "/settings/playback", nil, &prefs) == nil {
					preferences = &prefs
					loadedPreferences = true
				}
				stop()
			}
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				v.libraryError.Set(message(err))
				if err == nil {
					v.songs.Set(&data)
				}
				if preferences != nil && v.preferences.Get().Quality == "" {
					v.preferences.Set(*preferences)
				}
				if !background {
					v.busy.Set(false)
				}
			})
		} else {
			var data state
			err := playback.request(request, current, &data)
			data.SampledAt = time.Now()
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				if current.body != nil {
					v.commandError.Set(message(err))
					v.busy.Set(false)
				} else {
					v.playerError.Set(message(err))
				}
				if err == nil {
					if len(v.queueAdded) > 0 && (current.path == "/player/queue-add" || !slices.Equal(v.player.Get().Queue, data.Queue)) {
						for id := range v.queueAdded {
							if !slices.Contains(data.Queue, id) {
								delete(v.queueAdded, id)
							}
						}
					}
					v.player.Set(data)
					v.playerError.Set("")
				}
			})
		}
		cancel()
		if current.path == "/library/songs" {
			cmd = command{path: "/player/state"}
			continue
		}
		select {
		case <-ctx.Done():
			return
		case cmd = <-v.requests:
		case <-v.reload:
			cmd = command{path: "/library/songs"}
			backgroundRefresh = true
		case <-tick.C:
			cmd = command{path: "/player/state"}
		}
	}
}

func view() <-chan struct{} {
	v := &screen{songs: ui.NewSignal[*library](nil), player: ui.NewSignalFunc(state{}, nil), libraryError: ui.NewSignal(""), playerError: ui.NewSignal(""), commandError: ui.NewSignal(""), busy: ui.NewSignal(true), requests: make(chan command, 1)}
	v.preferences = ui.NewSignalFunc(playbackSettings{Translation: true, Romanization: true, CoverContentColor: true}, nil)
	v.settingsBusy = ui.NewSignal(false)
	v.settingsError = ui.NewSignal("")
	v.startupUpdate = ui.NewSignal[*appUpdateInfo](nil)
	v.queueSong = ui.NewSignal[*song](nil)
	v.favoritesRevision = ui.NewSignal(0)
	v.queueAdded = make(map[string]song)
	v.reload = make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	v.viewContext = ctx
	ui.OnCleanup(cancel)
	done := make(chan struct{})
	go func() {
		defer close(done)
		v.run(ctx)
	}()
	v.content()
	return done
}

func (v *screen) content() {
	ctx := ui.Current()
	ui.Themed(func() *ui.Theme {
		base := ctx.Theme()
		if ctx.Preferences().HighContrast {
			return base
		}
		return musesTheme(base)
	}).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(v.libraryShell)
}

func (v *screen) libraryShell() {
	query := ui.NewSignal("")
	localMusic := v.localMusicControls()
	results := ui.NewMemoFunc(func() []song {
		if data := v.songs.Get(); data != nil {
			return filter(data.Songs, query.Get())
		}
		return nil
	}, func(a, b []song) bool { return false })
	safe := ui.Current().SafeArea()
	row := s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8)).Children(func() {
		ui.Box().Style(s.Height(func() float32 { return safe.Get().Top }))
		startupUpdateDialog(v.startupUpdate)
		router := ui.NewRouter("/")
		router.Animation = &playerMotion
		router.Transition = ui.PageMatch
		artwork := v.playingArtwork()
		v.desktopLyrics(artwork)
		selected := ui.NewSignal(collectionSelection{})
		selectedSet := ui.NewSignal(exploreCollection{})
		selectedReview := ui.NewSignal("")
		queueOpen := ui.NewSignal(false)
		openQueue := func() { queueOpen.Set(true) }
		router.View(func(route *ui.Route) {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(10)).Children(func() {
				if route.Match("/player") {
					v.detail(router, artwork, openQueue)
					return
				}
				if route.Match("/albums") {
					libraryHeader(router, "专辑")
					browseCollections(router, selected, "/albums", "专辑", "albumId")
					return
				}
				if route.Match("/artists") {
					libraryHeader(router, "艺术家")
					browseCollections(router, selected, "/artists", "艺术家", "artistId")
					return
				}
				if route.Match("/collection") {
					v.collectionDetail(router, selected)
					return
				}
				if route.Match("/sources") {
					v.sourcesScreen(router)
					return
				}
				if route.Match("/online-sources") {
					onlineSourcesScreen(router)
					return
				}
				if route.Match("/history") {
					v.historyScreen(router)
					return
				}
				if route.Match("/statistics") {
					statisticsScreen(router)
					return
				}
				if route.Match("/downloads") {
					v.downloadsScreen(router)
					return
				}
				if route.Match("/scrape") {
					v.scrapeScreen(router, func(id string) {
						selectedReview.Set(id)
						router.Push("/scrape-review")
					})
					return
				}
				if route.Match("/scrape-review") {
					v.singleScrapeReview(router, selectedReview)
					return
				}
				if route.Match("/scrape-history") {
					v.scrapeHistoryScreen(router)
					return
				}
				if route.Match("/download-settings") {
					downloadSettingsScreen(router)
					return
				}
				if route.Match("/mine") {
					mineScreen(router)
					return
				}
				if route.Match("/settings") {
					v.settingsScreen(router)
					return
				}
				if route.Match("/webdav-sync") {
					v.webdavSyncScreen(router)
					return
				}
				if route.Match("/explore") {
					exploreLanding(router, selectedSet)
					return
				}
				if route.Match("/recommendations") {
					v.recommendationScreen(router)
					return
				}
				if route.Match("/recommendation-settings") {
					recommendationSettings(router)
					return
				}
				if route.Match("/charts") {
					chartCatalog(router, selectedSet)
					return
				}
				if route.Match("/search") {
					v.onlineSearchScreen(router)
					return
				}
				if route.Match("/chart") {
					v.exploreCollectionScreen(router, selectedSet)
					return
				}
				if route.Match("/favorites") {
					v.favoritesScreen(router)
					return
				}
				libraryHeader(router, "歌曲")
				ui.Row().Style(row, s.Height(40), s.Padding(0, 16)).Children(func() {
					searching := func() bool { return strings.TrimSpace(query.Get()) != "" }
					count := func() string {
						if v.songs.Get() == nil {
							if v.busy.Get() {
								return "正在加载…"
							}
							return "未加载"
						}
						return fmt.Sprintf("%d 首", len(results.Get()))
					}
					ui.Button("").Label(func() string { return "随机播放曲库全部歌曲，" + count() }).Style(flatControl(), s.FontSize(16)).Disabled(func() bool {
						library := v.songs.Get()
						return searching() || v.busy.Get() || library == nil || len(library.Songs) == 0
					}).OnClick(func() {
						if library := v.songs.Get(); library != nil && len(library.Songs) > 0 {
							first := library.Songs[rand.IntN(len(library.Songs))]
							v.send(command{"/player/play", map[string]string{"songId": first.ID, "shuffle": "true"}})
						}
					}).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.DynamicOn(searching, func(active bool) {
								if !active {
									ui.Icon(shuffleIcon).Style(s.FontSize(16))
								}
							})
							ui.Text(count).Style(s.SingleLine(true))
						})
					})
					ui.Box().Style(s.Grow(1), s.Width(0))
					ui.Button("刷新").Style(flatControl()).Disabled(v.busy.Get).OnClick(func() { v.send(command{path: "/library/songs"}) })
					ui.Button("音源").Style(flatControl()).OnClick(func() { router.Push("/sources") })
					ui.Button("历史记录").Style(flatControl()).OnClick(func() { router.Push("/history") })
				})
				ui.Row().Style(s.Width(s.Fill), s.Padding(0, 16)).Children(func() {
					ui.TextInput(query).Placeholder("搜索歌曲、歌手或专辑").Style(s.Width(s.Fill), s.Height(40),
						s.Background(s.Palette.Surface), s.BorderWidth(0), s.Radius(20), s.FontSize(16))
				})
				localMusic()
				ui.Dynamic(func() {
					if err := v.libraryError.Get(); err != "" {
						ui.Text(err).Style(s.MaxLines(2))
					}
				})
				ui.Box().Style(s.Grow(1), s.Height(0), s.Width(s.Fill)).Children(func() {
					list := ui.List(results, func(t song) string { return t.ID }, func(t song, _ ui.ListRow) {
						v.librarySongRow(t, play(t.ID))
					}).RowHeight(songRowHeight).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 12))
					scroll := ui.NewScrollState()
					list.TrackScroll(scroll)
					viewport := list.Size()
					currentID := ui.NewMemo(func() string { return v.player.Get().SongID })
					currentIndex := ui.NewMemo(func() int {
						id := currentID.Get()
						return slices.IndexFunc(results.Get(), func(track song) bool { return track.ID == id })
					})
					ui.DynamicOn(func() bool {
						index, height := currentIndex.Get(), viewport.Get().Height
						if index < 0 || height <= 0 || scroll.Scrolling() {
							return false
						}
						start := float32(index * songRowHeight)
						top := scroll.Y()
						return start+songRowHeight <= top || start >= top+height
					}, func(visible bool) {
						if visible {
							ui.Button("跳转到当前播放").Style(flatControl(), s.Position(s.Absolute), s.Right(16), s.Bottom(10),
								s.Background(s.Palette.Surface), s.Radius(22), s.Height(44), dockShadow).OnClick(func() {
								if index := currentIndex.Get(); index >= 0 {
									list.ScrollTo(index, s.Center, ui.Smooth)
								}
							})
						}
					})
				})
			})
		}).Style(s.Grow(1), s.Height(0), s.Width(s.Fill))
		ui.Dynamic(func() {
			for _, msg := range []string{v.playerError.Get(), v.commandError.Get(), v.player.Get().PlaybackError} {
				if msg != "" {
					ui.Text(msg).Style(s.MaxLines(2))
					break
				}
			}
		})
		ui.DynamicOn(func() bool { return router.Path() != "/player" }, func(visible bool) {
			if visible {
				v.miniPlayer(router, artwork, openQueue)
			}
		})
		bottomNavigation(router)
		ui.Box().Style(s.Height(func() float32 { return safe.Get().Bottom + 8 }))
		v.queueSheet(queueOpen)
		v.songActionsSheet(router)
	})
}

func (v *screen) playPauseLabel() string {
	if v.player.Get().IsPlaying {
		return "暂停"
	}
	return "继续"
}

func (v *screen) playPauseIcon() *ui.SVG {
	if v.player.Get().IsPlaying {
		return pauseIcon
	}
	return playIcon
}

func (v *screen) songRow(track song, action command) {
	v.songRowWithHighlight(track, action, func() bool { return v.player.Get().SongID == track.ID })
}

func (v *screen) songRowWithHighlight(track song, action command, current func() bool) {
	v.songRowWithSubtitle(track, track.subtitle(), action, current)
}

func (v *screen) songRowWithSubtitle(track song, subtitle string, action command, current func() bool) {
	ui.Button("").Label(track.label()).Disabled(v.busy.Get).OnClick(func() { v.send(action) }).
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
					ui.Text(title).Style(s.FontSize(15), s.LineHeight(20.0/15), s.SingleLine(true), s.TextColor(colorFor(s.Palette.Text)))
					if subtitle != "" {
						ui.Text(subtitle).Style(s.FontSize(12), s.LineHeight(16.0/12), s.SingleLine(true), s.TextColor(colorFor(s.Palette.TextMuted)))
					}
				})
			})
		})
}
