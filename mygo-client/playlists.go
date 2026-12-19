package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type recommendedPlaylist struct {
	ID, Title, CoverID, Creator string
	TrackCount                  *int
}

type featuredPlaylists struct {
	Playlists []recommendedPlaylist
	Message   string
}

type exploreSection[T any] struct {
	items    []T
	message  string
	revision int
}

func loadExploreSection[T any](revision func() int, failure string, fetch func(context.Context, bool) ([]T, string, error)) *ui.Signal[exploreSection[T]] {
	section := ui.NewSignalFunc(exploreSection[T]{revision: -1}, nil)
	result := ui.NewAsync(revision, func(ctx context.Context, revision int) (exploreSection[T], error) {
		request, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		items, notice, err := fetch(request, revision > 0)
		if err != nil {
			notice = failure
		}
		return exploreSection[T]{items: items, message: notice, revision: revision}, nil
	})
	ui.WatchFunc(result.Get, func(next, _ exploreSection[T]) {
		if len(next.items) == 0 && next.message != "" {
			next.items = section.Peek().items
		}
		section.Set(next)
	}, nil)
	return section
}

func exploreLanding(router *ui.Router, selected *ui.Signal[exploreCollection], scroll *ui.ScrollState) {
	ui.DynamicOn(func() bool { return router.Path() == "/explore" }, func(visible bool) {
		if !visible {
			return
		}
		playlistRevision := ui.NewSignal(0)
		chartRevision := ui.NewSignal(0)
		refreshing := ui.NewSignal(false)
		playlists := loadExploreSection(playlistRevision.Get, "推荐歌单加载失败，请重试", func(ctx context.Context, force bool) ([]recommendedPlaylist, string, error) {
			var data featuredPlaylists
			err := call(ctx, "/explore/playlists", map[string]bool{"refresh": force}, &data)
			return data.Playlists, data.Message, err
		})
		charts := loadExploreSection(chartRevision.Get, "排行榜加载失败，请重试", fetchChartCatalog)
		retryPlaylists := func() { playlistRevision.Set(playlistRevision.Get() + 1) }
		retryCharts := func() { chartRevision.Set(chartRevision.Get() + 1) }
		loadingPlaylists := func() bool { return playlists.Get().revision != playlistRevision.Get() }
		loadingCharts := func() bool { return charts.Get().revision != chartRevision.Get() }
		refresh := func() {
			refreshing.Set(true)
			retryPlaylists()
			retryCharts()
		}
		ui.Watch(func() bool {
			return !loadingPlaylists() && !loadingCharts()
		}, func(done, _ bool) {
			if done {
				refreshing.Set(false)
			}
		})

		ui.Row().Style(s.Width(s.Fill), s.Height(52), s.Padding(0, 16, 0, 26), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("首页").Style(s.Grow(1), s.FontSize(20), s.FontWeight(s.Semibold))
			ui.Button("刷新").Style(flatControl()).Disabled(refreshing.Get).OnClick(refresh)
			ui.Button("搜索").Style(flatControl()).OnClick(func() { router.Push("/search") })
		})
		window := ui.Current().Size()
		wide := ui.NewMemo(func() bool { return window.Get().Width >= 680 })
		coverSize := func() float32 {
			if wide.Get() {
				return 200
			}
			return 164
		}
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Direction(s.Vertical), s.Overflow(s.Scroll), s.Align(s.Center)).
			TrackScroll(scroll).PullToRefresh(refreshing, refresh).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(960), s.Gap(16), s.Dynamic(func() s.Attr {
				if wide.Get() {
					return s.Padding(8, 24, 24, 24)
				}
				return s.Padding(8, 16, 24, 16)
			})).Children(func() {
				recommendationPreview(router)
				ui.Text("推荐歌单").Style(s.PaddingTop(4), s.FontSize(19), s.FontWeight(s.Semibold))
				ui.Dynamic(func() {
					data := playlists.Get()
					if len(data.items) == 0 {
						exploreEmptyCard("正在加载推荐歌单…", "推荐歌单暂时不可用", data, loadingPlaylists, retryPlaylists)
						return
					}
					recommendedPlaylists(router, selected, data.items, coverSize)
					if data.message != "" {
						ui.Button(data.message+"，点击重试").Style(flatControl(), s.TextColor(s.Palette.TextMuted)).
							Disabled(loadingPlaylists).OnClick(retryPlaylists)
					}
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.PaddingTop(4)).Children(func() {
					ui.Text("排行榜").Style(s.Grow(1), s.FontSize(19), s.FontWeight(s.Semibold))
					ui.Button("").Label("全部榜单").Style(flatControl(), s.MinHeight(40), s.Padding(0, 4)).
						OnClick(func() { router.Push("/charts") }).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(2)).Children(func() {
							ui.Text("全部榜单").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							ui.Icon(chevronRightIcon).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
						})
					})
				})
				ui.Dynamic(func() {
					data := charts.Get()
					if len(data.items) == 0 {
						exploreEmptyCard("正在加载榜单…", "榜单暂时不可用", data, loadingCharts, retryCharts)
						return
					}
					ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
						for _, item := range data.items[:min(4, len(data.items))] {
							exploreChartCard(router, selected, item)
						}
						if data.message != "" {
							ui.Button(data.message+"，点击重试").Style(flatControl(), s.TextColor(s.Palette.TextMuted)).
								Disabled(loadingCharts).OnClick(retryCharts)
						}
					})
				})
			})
		})
	})
}

func exploreEmptyCard[T any](loading, unavailable string, data exploreSection[T], pending func() bool, retry func()) {
	if data.message != "" {
		unavailable = data.message
	}
	card := s.Of(s.Width(s.Fill), s.Padding(20), s.Radius(16), s.Background(s.Palette.Surface), s.TextColor(s.Palette.TextMuted))
	ui.DynamicOn(pending, func(pending bool) {
		if pending {
			ui.Text(loading).Style(card)
			return
		}
		ui.Button(unavailable+"，点击重试").Style(flatControl(), card, s.Align(s.Start)).OnClick(retry)
	})
}

func exploreArtwork(id func() string) *ui.Async[*ui.Bitmap] {
	return ui.NewAsync(id, func(ctx context.Context, id string) (*ui.Bitmap, error) {
		artwork, err := fetchArtwork(ctx, id, false)
		return artwork.bitmap, err
	})
}

func exploreCoverBackground(artwork func() *ui.Bitmap) {
	view := ui.Current()
	ui.Loading(func() {}, func() {
		ui.Dynamic(func() {
			if bitmap := artwork(); bitmap != nil {
				bounds := s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill))
				ui.Image(bitmap).Fit(ui.Cover).Style(bounds).Blur(28)
				ui.Box().Style(bounds, s.Dynamic(func() s.Attr {
					surface := view.Theme().Surface
					return ui.GradientFill(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
						{At: 0, Color: surface.Alpha(.95)}, {At: 1, Color: surface.Alpha(.6)},
					}})
				}))
			}
		})
	})
}

func exploreChartCard(router *ui.Router, selected *ui.Signal[exploreCollection], item chart) {
	cover := exploreArtwork(func() string { return item.CoverID })
	view := ui.Current()
	ui.Button("").Label(item.Name).Style(flatControl(), s.Width(s.Fill), s.MinHeight(100),
		s.Padding(12, 14, 12, 18), s.Radius(18), s.Overflow(s.Clip), s.Background(s.Palette.Surface)).
		OnClick(func() { openChart(router, selected, item) }).Children(func() {
		exploreCoverBackground(cover.Get)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(6)).Children(func() {
				ui.Text(item.Name).Style(s.FontSize(17), s.LineHeight(23.0/17), s.FontWeight(s.Semibold), s.MaxLines(2))
				if item.UpdateInfo != "" {
					ui.Text(item.UpdateInfo).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				}
			})
			ui.Box().Style(s.Width(78), s.Height(76), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Box().Style(s.Position(s.Absolute), s.Left(11), s.Top(6), s.Size(64), s.Radius(12), s.Rotate(9), s.Background(func() s.Color {
					return view.Theme().Text.Alpha(.10)
				}))
				artworkTile(cover.Get, "♪", 12, ui.Cover, s.Size(64), s.Rotate(-4))
			})
			ui.Icon(chevronRightIcon).Style(s.FontSize(16), s.Shrink(0), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func recommendedPlaylists(router *ui.Router, selected *ui.Signal[exploreCollection], playlists []recommendedPlaylist, coverSize func() float32) {
	shade := ui.GradientFill(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{At: 0, Color: s.Transparent},
		{At: .4, Color: s.Transparent},
		{At: .72, Color: s.RGBA(0, 0, 0, .3)},
		{At: 1, Color: s.RGBA(0, 0, 0, .8)},
	}})
	ui.Row().Style(s.Width(s.Fill), s.Height(func() float32 { return coverSize() + 28 }), s.Overflow(s.ScrollX), s.Gap(14)).Children(func() {
		for _, playlist := range playlists {
			ui.Button("").Label(playlist.Title).Style(flatControl(), s.Width(coverSize), s.MinWidth(coverSize), s.Padding(0)).
				OnClick(func() {
					selected.Set(exploreCollection{id: playlist.ID, title: playlist.Title})
					router.Push("/chart")
				}).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.Box().Style(s.Width(s.Fill), s.Height(coverSize), s.Radius(12)).Children(func() {
						collectionArtwork(playlist.CoverID, "♪", 12, s.Of(s.Width(s.Fill), s.Height(s.Fill)))
						ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0),
							s.Radius(12), shade, s.Direction(s.Vertical), s.Justify(s.End), s.Padding(12)).Children(func() {
							ui.Text(playlist.Title).Style(s.FontSize(14), s.LineHeight(19.0/14), s.FontWeight(s.Semibold),
								s.TextColor(s.Hex("#ffffff")), s.MaxLines(2))
						})
					})
					var details []string
					if playlist.TrackCount != nil {
						details = append(details, fmt.Sprintf("%d 首", *playlist.TrackCount))
					}
					if creator := strings.TrimSpace(playlist.Creator); creator != "" {
						details = append(details, creator)
					}
					if len(details) == 0 {
						details = append(details, "推荐歌单")
					}
					ui.Text(strings.Join(details, " · ")).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			})
		}
	})
}
