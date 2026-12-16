package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func mineScreen(router *ui.Router) {
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Text("我的").Style(s.Grow(1), s.FontSize(18), s.FontWeight(s.Semibold))
	})
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Overflow(s.ScrollY), s.Padding(8, 12, 16, 12), s.Gap(8)).Children(func() {
		ui.Text("曲库工具").Style(s.Padding(0, 4), s.FontSize(15), s.FontWeight(s.Semibold))
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
			mineLink(router, "音源", "/sources")
			mineLink(router, "刮削", "/scrape")
			mineLink(router, "下载", "/downloads")
			mineLink(router, "统计", "/statistics")
			mineLink(router, "历史记录", "/history")
			mineLink(router, "我喜欢", "/favorites")
		})
		ui.Text("应用").Style(s.Padding(0, 4), s.FontSize(15), s.FontWeight(s.Semibold))
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
			mineLink(router, "设置", "/settings")
		})
	})
}

func mineLink(router *ui.Router, title, path string) {
	ui.Button("").Label(title).Style(flatControl(), s.Width(s.Fill), s.Height(48), s.Padding(0, 14)).
		OnClick(func() { router.Push(path) }).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text(title).Style(s.FontSize(16))
				ui.Text("›").Style(s.FontSize(19), s.TextColor(s.Palette.TextMuted))
			})
		})
}

func (v *screen) favoritesScreen(router *ui.Router) {
	refresh := v.favoritesRevision
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Button("返回").Style(flatControl()).OnClick(router.Back)
		ui.Text("我喜欢").Style(s.Grow(1), s.FontSize(18), s.FontWeight(s.Semibold))
		ui.Button("刷新").Style(flatControl()).OnClick(func() { refresh.Set(refresh.Get() + 1) })
	})
	ui.DynamicOn(func() int {
		if router.Path() != "/favorites" {
			return -1
		}
		return refresh.Get()
	}, func(revision int) {
		if revision < 0 {
			return
		}
		loadPart("/library/favorites", func(ctx context.Context, path string) (library, error) {
			var data library
			err := call(ctx, path, nil, &data)
			return data, err
		}, func(data library) {
			if len(data.Songs) == 0 {
				ui.Text("暂无喜欢的音乐").Style(s.Padding(0, 16), s.TextColor(s.Palette.TextMuted))
				return
			}
			ui.List(data.Songs, func(track song) string { return track.ID }, func(track song, _ ui.ListRow) {
				v.librarySongRow(track, command{"/player/play", map[string]string{"songId": track.ID, "scope": "favorites"}})
			}).RowHeight(songRowHeight).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, 12))
		})
	})
}

type favoriteState struct{ Liked, Fixed bool }

func (v *screen) favoriteSongAction(id string) {
	loadPart(id, func(ctx context.Context, id string) (favoriteState, error) {
		var result favoriteState
		err := call(ctx, "/library/favorite", map[string]string{"songId": id}, &result)
		return result, err
	}, func(initial favoriteState) {
		if initial.Fixed {
			return
		}
		ctx, stop := context.WithCancel(context.Background())
		ui.OnCleanup(stop)
		value := ui.NewSignal(initial)
		saving := ui.NewSignal(false)
		failed := ui.NewSignal(false)
		label := func() string {
			if failed.Get() {
				return "保存喜欢标记失败，点击重试"
			}
			if value.Get().Fixed {
				return "曲库歌曲固定为我喜欢"
			}
			if value.Get().Liked {
				return "取消喜欢"
			}
			return "标记为我喜欢"
		}
		ui.Button(func() string {
			if failed.Get() {
				return "重试"
			}
			if value.Get().Liked {
				return "取消我喜欢"
			}
			return "标记我喜欢"
		}).Label(label).Style(flatControl(), s.FontSize(14), s.Height(40), s.MinWidth(40)).
			Disabled(func() bool { return saving.Get() || value.Get().Fixed || v.busy.Get() }).
			OnClick(func() {
				saving.Set(true)
				failed.Set(false)
				liked := !value.Get().Liked
				go func() {
					request, cancel := context.WithTimeout(ctx, 12*time.Second)
					defer cancel()
					var result favoriteState
					err := call(request, "/library/favorite", map[string]any{"songId": id, "liked": liked}, &result)
					mygo.RunOnMain(func() {
						if ctx.Err() != nil {
							return
						}
						saving.Set(false)
						if err != nil {
							failed.Set(true)
							return
						}
						value.Set(result)
						v.favoritesRevision.Set(v.favoritesRevision.Get() + 1)
					})
				}()
			})
	})
}
