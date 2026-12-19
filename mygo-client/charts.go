package main

import (
	"context"
	"fmt"
	"math/rand/v2"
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
	scroll := ui.NewScrollState()
	ui.DynamicOn(func() bool { return router.Path() == "/charts" }, func(visible bool) {
		if !visible {
			return
		}
		revision := ui.NewSignal(0)
		refreshing := ui.NewSignal(false)
		catalog := loadExploreSection(revision.Get, "排行榜加载失败，请重试", fetchChartCatalog)
		refresh := func() {
			refreshing.Set(true)
			revision.Set(revision.Get() + 1)
		}
		ui.Watch(func() bool { return catalog.Get().revision == revision.Get() }, func(done, _ bool) {
			if done {
				refreshing.Set(false)
			}
		})
		toolTopBar(router, "排行榜", nil, nil)
		items := func() []chart { return catalog.Get().items }
		ui.DynamicOn(func() bool { return len(items()) > 0 }, func(hasCharts bool) {
			if !hasCharts {
				refreshablePlaceholder(refreshing, refresh, func() string {
					if catalog.Get().revision < 0 {
						return "正在加载榜单…"
					}
					return "暂无排行榜"
				}, func() string {
					return catalog.Get().message
				})
				return
			}
			ui.Dynamic(func() { chartMessage(catalog.Get().message) })
			open := func(item chart) { openChart(router, selected, item) }
			const gap, padding, columns = 12, 16, 3
			cardWidth := ui.NewSignal[float32](100)
			grid := ui.GridView(items, func(item chart) string { return item.ID }, func(item chart, _ ui.ListRow) {
				chartCatalogCard(item, cardWidth.Get, func() { open(item) })
			}).CellSize(100, 141).OnActivate(open).ItemLabel(func(item chart) string { return item.Name }).
				Style(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Gap(gap), s.Padding(0, padding, padding, padding))
			grid.TrackScroll(scroll).PullToRefresh(refreshing, refresh)
			size := grid.Size()
			width := ui.NewMemo(func() float32 { return size.Get().Width })
			ui.Effect(func() {
				usable := width.Get() - 2*padding - (columns-1)*gap
				if usable <= columns {
					return
				}
				cell := usable / columns
				cardWidth.Set(cell)
				// 整数最小宽度避免浮点取整把三列挤成两列。
				grid.CellSize(float32(int(cell)), cell+41)
			})
		})
	})
}

func refreshablePlaceholder(refreshing *ui.Signal[bool], refresh func(), message, failure func() string) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Direction(s.Vertical), s.Overflow(s.Scroll),
		s.Align(s.Center), s.Justify(s.Center), s.Padding(16, 24)).
		PullToRefresh(refreshing, refresh).Children(func() {
		ui.Dynamic(func() {
			if err := failure(); err != "" {
				ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Text(err).Style(s.Width(s.Fill), s.TextAlign(s.Center), s.TextColor(s.Palette.TextMuted), s.MaxLines(3))
					ui.Button("重试").Style(flatControl()).Disabled(refreshing.Get).OnClick(refresh)
				})
				return
			}
			if text := message(); text != "" {
				ui.Text(text).Style(s.TextColor(s.Palette.TextMuted))
			}
		})
	})
}

func chartCatalogCard(item chart, size func() float32, open func()) {
	colors := [...][2]string{
		{"#e83967", "#ff918b"}, {"#0acb83", "#73e8aa"}, {"#5379a3", "#89a6c3"},
		{"#5249cd", "#aa80f7"}, {"#21b6dd", "#7bd9f5"}, {"#48bd4b", "#bce5d6"},
	}
	var hash int32
	for _, digit := range item.ID {
		hash = hash*31 + digit
	}
	pair := colors[int(hash&0x7fffffff)%len(colors)]
	gradient := ui.GradientFill(ui.LinearGradient{Angle: 135, Stops: []ui.GradientStop{
		{At: 0, Color: s.Hex(pair[0])}, {At: 1, Color: s.Hex(pair[1])},
	}})
	ui.Button("").Label(item.Name).Style(flatControl(), s.Width(s.Fill), s.Height(s.Fill), s.Padding(0)).OnClick(open).
		Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(5)).Children(func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(size), s.Radius(14), s.Padding(8), gradient,
					s.Align(s.Center), s.Justify(s.Center)).Draw(func(p *ui.Painter, r ui.Rect) {
					p.Clip(r, 14, func() {
						var shape ui.Path
						shape.MoveTo(r.X, r.Y+r.H*.62).
							LineTo(r.X+r.W*.35, r.Y+r.H*.26).
							QuadTo(r.X+r.W*.5, r.Y+r.H*.13, r.X+r.W*.65, r.Y+r.H*.3).
							LineTo(r.X+r.W, r.Y+r.H*.68).
							LineTo(r.X+r.W, r.Y+r.H).
							LineTo(r.X, r.Y+r.H).Close()
						p.FillPath(&shape, s.RGBA(255, 255, 255, .13))
					})
				}).Children(func() {
					ui.Text(item.Name).Style(s.Width(s.Fill), s.TextAlign(s.Center), s.TextColor(s.Hex("#ffffff")),
						s.FontSize(18), s.FontWeight(s.Bold), s.MaxLines(2))
				})
				ui.Text(item.Name).Style(s.Width(s.Fill), s.FontSize(13), s.SingleLine(true))
				if item.UpdateInfo != "" {
					ui.Text(item.UpdateInfo).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				}
			})
		})
}

type chartCatalogResult struct {
	Charts  []chart
	Message string
}

func fetchChartCatalog(ctx context.Context, force bool) ([]chart, string, error) {
	var result chartCatalogResult
	err := call(ctx, "/explore/charts", map[string]bool{"refresh": force}, &result)
	return result.Charts, result.Message, err
}

func (v *screen) exploreCollectionScreen(router *ui.Router, selected *ui.Signal[exploreCollection]) {
	view := ui.Current()
	ui.DynamicOn(func() exploreCollection {
		if router.Path() != "/chart" {
			return exploreCollection{}
		}
		return selected.Get()
	}, func(item exploreCollection) {
		if item.id == "" {
			return
		}
		revision := ui.NewSignal(0)
		refreshing := ui.NewSignal(true)
		status := ui.NewSignal("")
		page := ui.NewSignalFunc(searchPage{}, nil)
		liked := v.onlineLikedSongs(func() string { return page.Get().PageID })
		scroll := ui.NewScrollState()
		type collectionResult struct {
			page searchPage
			err  string
		}
		result := ui.NewAsync(revision.Get, func(ctx context.Context, rev int) (collectionResult, error) {
			request, stop := context.WithTimeout(ctx, 25*time.Second)
			defer stop()
			var data searchPage
			err := call(request, "/explore/chart-songs", map[string]any{"chartId": item.id, "refresh": rev > 0}, &data)
			return collectionResult{page: data, err: message(err)}, nil
		})
		ui.WatchFunc(result.Get, func(data, _ collectionResult) {
			switch {
			case data.err == "":
				page.Set(data.page)
				for _, message := range data.page.Messages {
					view.Toast(message.Text)
				}
			case len(page.Peek().Songs) > 0:
				view.Toast(data.err)
			default:
				status.Set(data.err)
			}
			refreshing.Set(false)
		}, nil)
		refresh := func() {
			status.Set("")
			refreshing.Set(true)
			revision.Set(revision.Peek() + 1)
		}
		if item.ranked {
			toolTopBar(router, item.title, nil, nil)
		} else {
			detailTopBar(router, item.title, "刷新歌单", refreshing.Get, refresh)
		}
		ui.Dynamic(func() {
			data := page.Get()
			if len(data.Songs) == 0 {
				refreshablePlaceholder(refreshing, refresh, func() string {
					if refreshing.Get() {
						return ""
					}
					return "暂无歌曲"
				}, status.Get)
				return
			}
			v.exploreCollectionSongs(data, liked, scroll, refreshing, refresh)
		})
	})
}

func (v *screen) exploreCollectionSongs(page searchPage, liked func(string) bool, scroll *ui.ScrollState, refreshing *ui.Signal[bool], refresh func()) {
	play := func(track song, shuffle bool) command {
		args := map[string]string{"songId": track.ID, "scope": "search", "pageId": page.PageID}
		if shuffle {
			args["shuffle"] = "true"
		}
		return command{"/player/play", args}
	}
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
		count := fmt.Sprint(len(page.Songs))
		ui.Button("").Label("随机播放全部歌曲，" + count).Style(flatControl()).Disabled(v.busy.Get).OnClick(func() {
			v.send(play(page.Songs[rand.IntN(len(page.Songs))], true))
		}).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Icon(shuffleIcon).Style(s.FontSize(16))
				ui.Text(count)
			})
		})
	})
	v.songListWithJump(func() []song { return page.Songs }, func(track song) {
		ui.Row().Style(s.Width(s.Fill), s.Height(songRowHeight), s.Align(s.Center), s.Gap(4)).Children(func() {
			ui.Box().Style(s.Grow(1), s.Width(0)).Children(func() {
				v.songRowWithDetails(track, track.subtitle(), play(track, false),
					func() bool { return v.player.Get().SongID == track.ID }, false, func() bool { return liked(track.ID) }, "")
			})
			v.songActionButton(songActions{track: track, onlineSearch: true})
		})
	}, scroll, func(list *ui.ListElement[song, string]) {
		list.PullToRefresh(refreshing, refresh)
	})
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
