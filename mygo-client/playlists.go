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

func exploreLanding(router *ui.Router, selected *ui.Signal[exploreCollection]) {
	ui.DynamicOn(func() bool { return router.Path() == "/explore" }, func(visible bool) {
		if !visible {
			return
		}
		revision := ui.NewSignal(0)
		refreshing := ui.NewSignal(false)
		playlists := loadExploreSection(revision.Get, "推荐歌单加载失败，请重试", func(ctx context.Context, force bool) ([]recommendedPlaylist, string, error) {
			var data featuredPlaylists
			err := call(ctx, "/explore/playlists", map[string]bool{"refresh": force}, &data)
			return data.Playlists, data.Message, err
		})
		charts := loadExploreSection(revision.Get, "排行榜加载失败，请重试", func(ctx context.Context, force bool) ([]chart, string, error) {
			var data chartCatalogResult
			err := call(ctx, "/explore/charts", map[string]bool{"refresh": force}, &data)
			return data.Charts, data.Message, err
		})
		refresh := func() {
			refreshing.Set(true)
			revision.Set(revision.Get() + 1)
		}
		ui.Watch(func() bool {
			return playlists.Get().revision == revision.Get() && charts.Get().revision == revision.Get()
		}, func(done, _ bool) {
			if done {
				refreshing.Set(false)
			}
		})

		ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("探索").Style(s.Grow(1), s.FontSize(18), s.FontWeight(s.Semibold))
			ui.Button("刷新").Style(flatControl()).Disabled(refreshing.Get).OnClick(refresh)
			ui.Button("在线搜索").Style(flatControl()).OnClick(func() { router.Push("/search") })
		})
		window := ui.Current().Size()
		wide := ui.NewMemo(func() bool { return window.Get().Width >= 680 })
		coverSize := func() float32 {
			if wide.Get() {
				return 200
			}
			return 164
		}
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Direction(s.Vertical), s.Overflow(s.ScrollY), s.Align(s.Center)).
			PullToRefresh(refreshing, refresh).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(960), s.Gap(16), s.Dynamic(func() s.Attr {
				if wide.Get() {
					return s.Padding(8, 24, 24, 24)
				}
				return s.Padding(8, 16, 24, 16)
			})).Children(func() {
				recommendationPreview(router)
				ui.Text("推荐歌单").Style(s.FontSize(19), s.FontWeight(s.Semibold))
				ui.Dynamic(func() {
					data := playlists.Get()
					if data.revision < 0 {
						ui.Text("正在加载推荐歌单…").Style(s.TextColor(s.Palette.TextMuted))
						return
					}
					if data.message != "" {
						ui.Text(data.message).Style(s.TextColor(s.Palette.TextMuted))
						ui.Button("重试").Label("重试加载推荐歌单").Style(flatControl()).Disabled(refreshing.Get).OnClick(refresh)
					} else if len(data.items) == 0 {
						ui.Text("暂无推荐歌单").Style(s.TextColor(s.Palette.TextMuted))
					}
					if len(data.items) > 0 {
						recommendedPlaylists(router, selected, data.items, coverSize)
					}
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.Text("排行榜").Style(s.Grow(1), s.FontSize(19), s.FontWeight(s.Semibold))
					ui.Button("全部榜单").Style(flatControl()).OnClick(func() { router.Push("/charts") })
				})
				ui.Dynamic(func() {
					data := charts.Get()
					if data.revision < 0 {
						ui.Text("正在加载榜单…").Style(s.TextColor(s.Palette.TextMuted))
						return
					}
					if data.message != "" {
						ui.Text(data.message).Style(s.TextColor(s.Palette.TextMuted))
						ui.Button("重试").Label("重试加载排行榜").Style(flatControl()).Disabled(refreshing.Get).OnClick(refresh)
					} else if len(data.items) == 0 {
						ui.Text("暂无排行榜").Style(s.TextColor(s.Palette.TextMuted))
					}
					for _, item := range data.items[:min(4, len(data.items))] {
						exploreChartCard(router, selected, item)
					}
				})
			})
		})
	})
}

func exploreChartCard(router *ui.Router, selected *ui.Signal[exploreCollection], item chart) {
	ui.Button("").Label(item.Name).Style(flatControl(), s.Width(s.Fill), s.Height(100),
		s.Padding(12, 16), s.Radius(18), s.Background(s.Palette.Surface)).
		OnClick(func() { openChart(router, selected, item) }).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(6)).Children(func() {
				ui.Text(item.Name).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.MaxLines(2))
				if item.UpdateInfo != "" {
					ui.Text(item.UpdateInfo).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				}
			})
			coverTile(item.CoverID, 64, 12, "♪")
			ui.Text("›").Style(s.FontSize(19), s.TextColor(s.Palette.TextMuted))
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
					if playlist.Creator != "" {
						details = append(details, playlist.Creator)
					}
					if len(details) > 0 {
						ui.Text(strings.Join(details, " · ")).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					}
				})
			})
		}
	})
}
