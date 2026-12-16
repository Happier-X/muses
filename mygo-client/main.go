package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func main() {
	mygo.App.SetName("Muses")
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{Title: "Muses · 曲库", Width: 760, Height: 680, MinWidth: 340, MinHeight: 400, Content: ui.View(view)})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

type screen struct {
	songs                                   *ui.Signal[*library]
	player                                  *ui.Signal[state]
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
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	cmd := command{path: "/library/songs"}
	backgroundRefresh := false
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
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				v.libraryError.Set(message(err))
				if err == nil {
					v.songs.Set(&data)
				}
				if !background {
					v.busy.Set(false)
				}
			})
		} else {
			var data state
			err := call(request, current.path, current.body, &data)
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

func view() {
	v := &screen{songs: ui.NewSignal[*library](nil), player: ui.NewSignal(state{}), libraryError: ui.NewSignal(""), playerError: ui.NewSignal(""), commandError: ui.NewSignal(""), busy: ui.NewSignal(true), requests: make(chan command, 1)}
	v.reload = make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	go v.run(ctx)
	v.content()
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
		router := ui.NewRouter("/")
		router.Animation = &playerMotion
		router.Transition = ui.PageMatch
		artwork := v.playingArtwork()
		selected := ui.NewSignal(collectionSelection{})
		router.View(func(route *ui.Route) {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(10)).Children(func() {
				if route.Match("/player") {
					v.detail(router, artwork)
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
				libraryHeader(router, "歌曲")
				ui.Row().Style(row, s.Height(40), s.Padding(0, 16)).Children(func() {
					ui.Text(func() string {
						if v.songs.Get() == nil {
							if v.busy.Get() {
								return "正在加载…"
							}
							return "未加载"
						}
						return fmt.Sprintf("%d 首", len(results.Get()))
					}).Style(s.FontSize(16), s.Grow(1), s.Width(0), s.SingleLine(true))
					ui.Button("刷新").Style(flatControl()).Disabled(v.busy.Get).OnClick(func() { v.send(command{path: "/library/songs"}) })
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
				ui.List(results, func(t song) string { return t.ID }, func(t song, _ ui.ListRow) {
					v.songRow(t, play(t.ID))
				}).RowHeight(songRowHeight).Style(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Padding(0, 12))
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
				v.miniPlayer(router, artwork)
			}
		})
		ui.Box().Style(s.Height(func() float32 { return safe.Get().Bottom + 8 }))
	})
}

func (v *screen) playerControls() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.ProgressBar(func() float64 {
			p := v.player.Get()
			if p.DurationMs <= 0 {
				return 0
			}
			return min(1, max(0, float64(p.PositionMs)/float64(p.DurationMs)))
		}).Style(s.Width(s.Fill), s.Height(4), s.Radius(2), s.Background(s.RGBA(255, 255, 255, 0.22)), s.TextColor(s.Hex("#ffffff")))
		ui.Text(func() string {
			p := v.player.Get()
			if v.playerError.Get() != "" {
				return "播放状态不可用"
			}
			if p.SongID == "" {
				return "—"
			}
			status := "已暂停"
			if p.IsPlaying {
				status = "播放中"
			}
			return status + "   " + clock(p.PositionMs) + " / " + clock(p.DurationMs)
		}).Style(s.Width(s.Fill), s.TextAlign(s.Center), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(24), s.Justify(s.Center)).Children(func() {
			mediaButton(func() string { return "上一首" }, func() *ui.SVG { return previousIcon }, 48, 28, v.busy.Get, func() { v.send(control("previous")) })
			mediaButton(v.playPauseLabel, v.playPauseIcon, 48, 28, v.busy.Get, func() { v.send(control("toggle")) })
			mediaButton(func() string { return "下一首" }, func() *ui.SVG { return nextIcon }, 48, 28, v.busy.Get, func() { v.send(control("next")) })
		})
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
						if v.player.Get().SongID == track.ID {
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
					if subtitle := track.subtitle(); subtitle != "" {
						ui.Text(subtitle).Style(s.FontSize(12), s.LineHeight(16.0/12), s.SingleLine(true), s.TextColor(colorFor(s.Palette.TextMuted)))
					}
				})
			})
		})
}
