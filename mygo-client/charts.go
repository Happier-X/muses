package main

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type chart struct{ ID, Name, UpdateInfo, CoverID string }

type exploreCollection struct {
	id, title string
	ranked    bool
}

func openChart(router *ui.Router, selected *ui.Signal[exploreCollection], item chart) {
	selected.Set(exploreCollection{id: item.ID, title: item.Name, ranked: true})
	router.Push("/chart")
}

func chartCatalog(router *ui.Router, selected *ui.Signal[exploreCollection]) {
	refresh := ui.NewSignal(0)
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Button("返回探索").Style(flatControl()).OnClick(router.Back)
		ui.Text("排行榜").Style(s.Grow(1), s.FontSize(18), s.FontWeight(s.Semibold))
		ui.Button("刷新").Style(flatControl()).OnClick(func() { refresh.Set(refresh.Get() + 1) })
	})
	loadChartCatalog(router, "/charts", refresh, func(items []chart) {
		open := func(item chart) { openChart(router, selected, item) }
		ui.GridView(items, func(item chart) string { return item.ID }, func(item chart, _ ui.ListRow) {
			ui.Button("").Label(item.Name).OnClick(func() { open(item) }).Style(flatControl(),
				s.Width(s.Fill), s.Height(s.Fill), s.Radius(12), s.Padding(10), s.Background(s.Palette.Surface)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(5)).Children(func() {
					collectionArtwork(item.CoverID, "♪", 8, s.Of(s.Width(s.Fill), s.Grow(1), s.Height(0)))
					ui.Text(item.Name).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.SingleLine(true))
					if item.UpdateInfo != "" {
						ui.Text(item.UpdateInfo).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					}
				})
			})
		}).CellSize(134, 167).OnActivate(open).ItemLabel(func(item chart) string { return item.Name }).
			Style(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Gap(12), s.Padding(0, 16, 16, 16))
	})
}

func loadChartCatalog(router *ui.Router, route string, refresh *ui.Signal[int], show func([]chart)) {
	lastRefresh := refresh.Get()
	ui.DynamicOn(func() int {
		if router.Path() != route {
			return -1
		}
		return refresh.Get()
	}, func(revision int) {
		if revision < 0 {
			return
		}
		force := revision != lastRefresh
		lastRefresh = revision
		loadExplorePart(force, func(ctx context.Context, force bool) (chartCatalogResult, error) {
			var result chartCatalogResult
			err := call(ctx, "/explore/charts", map[string]bool{"refresh": force}, &result)
			return result, err
		}, func(result chartCatalogResult) {
			chartMessage(result.Message)
			if len(result.Charts) == 0 {
				chartMessage("暂无排行榜")
				return
			}
			show(result.Charts)
		})
	})
}

type chartCatalogResult struct {
	Charts  []chart
	Message string
}

func (v *screen) exploreCollectionScreen(router *ui.Router, selected *ui.Signal[exploreCollection]) {
	refresh := ui.NewSignal(0)
	lastRefresh := 0
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Button("返回").Style(flatControl()).OnClick(router.Back)
		ui.Text(func() string { return selected.Get().title }).Style(s.Grow(1), s.Width(0), s.FontSize(18), s.FontWeight(s.Semibold), s.SingleLine(true))
		ui.Button("刷新").Style(flatControl()).OnClick(func() { refresh.Set(refresh.Get() + 1) })
	})
	type request struct {
		item     exploreCollection
		revision int
	}
	ui.DynamicOn(func() request {
		if router.Path() != "/chart" {
			return request{}
		}
		return request{selected.Get(), refresh.Get()}
	}, func(key request) {
		if key.item.id == "" {
			return
		}
		force := key.revision != lastRefresh
		lastRefresh = key.revision
		loadExplorePart(key.item.id, func(ctx context.Context, id string) (searchPage, error) {
			var result searchPage
			args := map[string]any{"chartId": id, "refresh": force}
			err := call(ctx, "/explore/chart-songs", args, &result)
			return result, err
		}, func(page searchPage) { v.exploreCollectionSongs(page, key.item.ranked) })
	})
}

func (v *screen) exploreCollectionSongs(page searchPage, ranked bool) {
	for _, message := range page.Messages {
		chartMessage(message.Text)
	}
	if len(page.Songs) == 0 {
		chartMessage("暂无歌曲")
		return
	}
	play := func(track song, shuffle string) command {
		return command{"/player/play", map[string]string{"songId": track.ID, "scope": "search", "pageId": page.PageID, "shuffle": shuffle}}
	}
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
		if !ranked {
			ui.Button("播放全部").Style(flatControl()).Disabled(v.busy.Get).OnClick(func() {
				v.send(play(page.Songs[0], "false"))
			})
		}
		ui.Button("随机播放").Style(flatControl()).Disabled(v.busy.Get).OnClick(func() {
			v.send(play(page.Songs[rand.IntN(len(page.Songs))], "true"))
		})
		ui.Text(fmt.Sprintf("%d 首", len(page.Songs))).Style(s.TextColor(s.Palette.TextMuted))
	})
	ranks := make(map[string]int, len(page.Songs))
	if ranked {
		for i, track := range page.Songs {
			ranks[track.ID] = i + 1
		}
	}
	ui.List(page.Songs, func(track song) string { return track.ID }, func(track song, _ ui.ListRow) {
		subtitle := track.subtitle()
		if ranked {
			subtitle = strings.TrimSuffix(fmt.Sprintf("第 %d 名 · %s", ranks[track.ID], subtitle), " · ")
		}
		v.songRowWithSubtitle(track, subtitle, play(track, "false"), func() bool { return v.player.Get().SongID == track.ID })
	}).RowHeight(songRowHeight).Style(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Padding(0, 12))
}

func loadExplorePart[K comparable, T any](key K, fetch func(context.Context, K) (T, error), show func(T)) {
	ui.Errored(func(err error, retry func()) {
		chartMessage(err.Error())
		ui.Button("重试").Style(flatControl()).OnClick(retry)
	}, func() {
		ui.Loading(func() { chartMessage("正在加载…") }, func() {
			result := ui.NewAsync(func() K { return key }, func(ctx context.Context, key K) (T, error) {
				ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
				defer cancel()
				return fetch(ctx, key)
			})
			ui.Dynamic(func() { show(result.Get()) })
		})
	})
}

func chartMessage(text string) {
	if text != "" {
		ui.Text(text).Style(s.Padding(0, 16), s.TextColor(s.Palette.TextMuted), s.MaxLines(3))
	}
}
