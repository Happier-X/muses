package main

import (
	"context"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type recommendedPlaylist struct {
	ID, Title, CoverID, Creator string
	TrackCount                  *int
}

func exploreLanding(router *ui.Router, selected *ui.Signal[exploreCollection]) {
	refresh := ui.NewSignal(0)
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text("探索").Style(s.Grow(1), s.FontSize(18), s.FontWeight(s.Semibold))
		ui.Button("刷新").Style(flatControl()).OnClick(func() { refresh.Set(refresh.Get() + 1) })
		ui.Button("在线搜索").Style(flatControl()).OnClick(func() { router.Push("/search") })
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Overflow(s.ScrollY), s.Gap(12), s.Padding(0, 0, 16, 0)).Children(func() {
		recommendationPreview(router)
		ui.Text("推荐歌单").Style(s.Padding(0, 16), s.FontSize(19), s.FontWeight(s.Semibold))
		recommendedPlaylists(router, selected, refresh)
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, 16), s.Align(s.Center)).Children(func() {
			ui.Text("排行榜").Style(s.Grow(1), s.FontSize(19), s.FontWeight(s.Semibold))
			ui.Button("全部榜单").Style(flatControl()).OnClick(func() { router.Push("/charts") })
		})
		loadChartCatalog(router, "/explore", refresh, func(items []chart) {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 16), s.Gap(8)).Children(func() {
				for _, item := range items[:min(4, len(items))] {
					ui.Button("").Label(item.Name).Style(flatControl(), s.Width(s.Fill), s.Height(84),
						s.Padding(10, 12), s.Radius(12), s.Background(s.Palette.Surface)).OnClick(func() {
						openChart(router, selected, item)
					}).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
							ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(5)).Children(func() {
								ui.Text(item.Name).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.SingleLine(true))
								if item.UpdateInfo != "" {
									ui.Text(item.UpdateInfo).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
								}
							})
							coverTile(item.CoverID, 60, 8, "♪")
						})
					})
				}
			})
		})
	})
}

func recommendedPlaylists(router *ui.Router, selected *ui.Signal[exploreCollection], refresh *ui.Signal[int]) {
	lastRefresh := refresh.Get()
	ui.DynamicOn(func() int {
		if router.Path() != "/explore" {
			return -1
		}
		return refresh.Get()
	}, func(revision int) {
		if revision < 0 {
			return
		}
		force := revision != lastRefresh
		lastRefresh = revision
		type response struct {
			Playlists []recommendedPlaylist
			Message   string
		}
		loadExplorePart(force, func(ctx context.Context, force bool) (response, error) {
			var result response
			err := call(ctx, "/explore/playlists", map[string]bool{"refresh": force}, &result)
			return result, err
		}, func(result response) {
			chartMessage(result.Message)
			ui.Row().Style(s.Width(s.Fill), s.Height(192), s.Overflow(s.ScrollX), s.Padding(0, 16), s.Gap(12)).Children(func() {
				for _, playlist := range result.Playlists {
					ui.Button("").Label(playlist.Title).Style(flatControl(), s.Width(142), s.MinWidth(142), s.Height(182),
						s.Radius(12), s.Padding(8), s.Background(s.Palette.Surface)).OnClick(func() {
						selected.Set(exploreCollection{id: playlist.ID, title: playlist.Title})
						router.Push("/chart")
					}).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(5)).Children(func() {
							collectionArtwork(playlist.CoverID, "♪", 8, s.Of(s.Width(s.Fill), s.Grow(1), s.Height(0)))
							ui.Text(playlist.Title).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.MaxLines(2))
							var parts []string
							if playlist.TrackCount != nil {
								parts = append(parts, fmt.Sprintf("%d 首", *playlist.TrackCount))
							}
							if playlist.Creator != "" {
								parts = append(parts, playlist.Creator)
							}
							if len(parts) > 0 {
								ui.Text(strings.Join(parts, " · ")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
							}
						})
					})
				}
			})
		})
	})
}
