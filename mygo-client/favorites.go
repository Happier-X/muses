package main

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func mineScreen(router *ui.Router, scroll *ui.ScrollState) {
	ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Background(s.Palette.Background)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(52), s.Shrink(0), s.Padding(0, 26), s.Align(s.Center)).Children(func() {
			ui.Text("我的").Style(s.FontSize(20), s.FontWeight(s.Semibold))
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Direction(s.Vertical), s.Overflow(s.Scroll),
			s.PaddingTop(8), dockListPadding(8)).TrackScroll(scroll).Children(func() {
			settingsGroup("曲库工具", func() {
				mineLink(router, "音源", "/sources")
				mineLink(router, "刮削", "/scrape")
				mineLink(router, "下载", "/downloads")
				mineLink(router, "统计", "/statistics")
				mineLink(router, "历史记录", "/history")
			})
			settingsGroup("应用", func() {
				mineLink(router, "设置", "/settings")
			})
		})
	})
}

func settingsGroup(title string, rows func()) {
	ui.Text(title).Style(s.Width(s.Fill), s.Padding(8, 28), s.FontSize(14), s.TextColor(s.Palette.TextMuted))
	ui.Box().Style(s.Width(s.Fill), s.Padding(0, 12)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.Radius(16), s.Overflow(s.Clip)).Children(rows)
	})
}

func mineLink(router *ui.Router, title, path string) {
	mineLinkSummary(router, title, nil, path)
}

func mineLinkSummary(router *ui.Router, title string, summary func() string, path string) {
	ui.Button("").Label(title).Style(s.Width(s.Fill), s.MinHeight(52), s.Padding(16), s.Radius(0),
		s.Background(s.Transparent), s.BorderWidth(0), s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)), pressMotion).
		OnClick(func() { router.Push(path) }).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			if summary == nil {
				ui.Text(title).Style(s.Width(0), s.Grow(1), s.FontSize(16))
			} else {
				ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(3)).Children(func() {
					ui.Text(title).Style(s.FontSize(16))
					ui.Text(summary).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
				})
			}
			ui.Icon(chevronRightIcon).Style(s.FontSize(16), s.Shrink(0), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (v *screen) favoritesScreen(router *ui.Router, scroll *ui.ScrollState) {
	refresh := v.favoritesRevision
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 16), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Button("返回").Style(flatControl()).OnClick(router.Back)
		ui.Text("我喜欢").Style(s.Grow(1), s.FontSize(18), s.FontWeight(s.Semibold))
		ui.Button("刷新").Style(flatControl()).OnClick(func() { refresh.Set(refresh.Get() + 1) })
	})
	ui.Show(func() bool { return router.Path() == "/favorites" }, func() {
		v.favoriteList(scroll, loadFavorites)
	})
}

func (v *screen) favoriteList(scroll *ui.ScrollState, load func(context.Context) (library, error)) {
	type key struct {
		revision int
		songs    *library
	}
	result := ui.NewAsync(func() key {
		return key{v.favoritesRevision.Get(), v.songs.Get()}
	}, func(ctx context.Context, _ key) (*library, error) {
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		data, err := load(ctx)
		return &data, err
	})

	// 仅成功时替换列表，刷新中或失败时保留上一次的内容和滚动位置。
	current := ui.NewSignal[*library](nil)
	ui.Watch(func() *library {
		if result.Err() != nil {
			return result.Peek()
		}
		return result.Get()
	}, func(data, _ *library) { current.Set(data) })
	ui.Show(func() bool { return result.Err() != nil }, func() {
		ui.Row().Style(s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("读取喜欢的音乐失败").Style(s.TextColor(s.Palette.TextMuted))
			ui.Button("重试").Style(flatControl()).OnClick(func() { ui.Refresh(result) })
		})
	})
	ui.Show(func() bool { return current.Get() == nil && result.Err() == nil }, func() {
		ui.Text("加载中…").Style(s.Padding(0, 16), s.TextColor(s.Palette.TextMuted))
	})
	ui.Show(func() bool {
		data := current.Get()
		return data != nil && len(data.Songs) == 0 && result.Err() == nil
	}, func() {
		ui.Text("暂无喜欢的音乐").Style(s.Padding(0, 16), s.TextColor(s.Palette.TextMuted))
	})
	ui.List(func() []song {
		if data := current.Get(); data != nil {
			return data.Songs
		}
		return nil
	}, func(track song) string { return track.ID }, func(track song, _ ui.ListRow) {
		v.songRowWithActions(track, track.subtitle(), command{path: "/player/play", body: map[string]string{"songId": track.ID, "scope": "favorites"}}, true)
	}).RowHeight(songRowHeight).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, 12)).TrackScroll(scroll)
}

type favoriteState struct{ Liked, Fixed bool }

type favoriteRequest func(context.Context, string, *bool) (favoriteState, error)

type favoriteEditor struct {
	savedRevision  int
	value          *ui.Signal[favoriteState]
	saving, failed *ui.Signal[bool]
	toggle         func()
}

func (editor favoriteEditor) label() string {
	if editor.failed.Get() {
		return "保存喜欢标记失败，点击重试"
	}
	switch value := editor.value.Get(); {
	case value.Fixed:
		return "曲库歌曲已喜欢"
	case value.Liked:
		return "取消我喜欢"
	default:
		return "标记我喜欢"
	}
}

func (v *screen) editFavorite(id string, initial favoriteState, onSaved func(), requestFavorite favoriteRequest) *favoriteEditor {
	ctx, stop := context.WithCancel(context.Background())
	ui.OnCleanup(stop)
	view := ui.Current()
	editor := &favoriteEditor{value: ui.NewSignal(initial), saving: ui.NewSignal(false), failed: ui.NewSignal(false)}
	editor.toggle = func() {
		if editor.saving.Peek() || editor.value.Peek().Fixed || v.busy.Peek() {
			return
		}
		editor.saving.Set(true)
		editor.failed.Set(false)
		before := editor.value.Peek().Liked
		startRevision := v.favoritesRevision.Peek()
		liked := !before
		go func() {
			request, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			result, err := requestFavorite(request, id, &liked)
			view.Post(func() {
				if ctx.Err() != nil {
					return
				}
				editor.saving.Set(false)
				if err != nil {
					editor.failed.Set(true)
					return
				}
				editor.value.Set(result)
				revision := v.favoritesRevision.Peek()
				// 期间其他入口也有提交时，完成后仍需重新确认最终状态。
				if revision == startRevision {
					editor.savedRevision = revision + 1
				}
				v.favoritesRevision.Set(revision + 1)
				if result.Liked != before {
					if result.Liked {
						view.Toast("已标记我喜欢")
					} else {
						view.Toast("已取消我喜欢")
					}
				}
				if onSaved != nil {
					onSaved()
				}
			})
		}()
	}
	return editor
}

func (v *screen) favoriteSongAction(id string, onSaved func()) {
	loadPart(id, func(ctx context.Context, id string) (favoriteState, error) {
		return requestFavorite(ctx, id, nil)
	}, func(initial favoriteState) {
		if initial.Fixed {
			return
		}
		editor := v.editFavorite(id, initial, onSaved, requestFavorite)
		ui.Button(func() string {
			if editor.failed.Get() {
				return "重试"
			}
			return editor.label()
		}).Label(editor.label).Style(songActionStyle()).
			Disabled(func() bool { return editor.saving.Get() || editor.value.Get().Fixed || v.busy.Get() }).
			OnClick(editor.toggle)
	})
}

func (v *screen) playerFavoriteButton(id string, contentColor func() s.Color) {
	v.playerFavoriteControl(id, contentColor, requestFavorite)
}

func (v *screen) playerFavoriteControl(id string, contentColor func() s.Color, requestFavorite favoriteRequest) {
	view := ui.Current()
	style := s.Of(flatControl(), s.Size(40), s.Shrink(0), s.Radius(20), s.Padding(0), s.FontSize(23))
	ui.Errored(func(_ error, retry func()) {
		ui.Button("♡").Label("无法读取喜欢状态，点击重试").Style(style, s.TextColor(func() s.Color {
			return contentColor().Alpha(.6)
		})).OnClick(retry)
	}, func() {
		ui.Loading(func() {
			ui.Button("♡").Label("正在读取喜欢状态").Style(style).Disabled(true)
		}, func() {
			editor := v.editFavorite(id, favoriteState{}, nil, requestFavorite)
			// 本按钮的提交已返回最终状态。保存期间暂缓外部刷新，避免覆盖正在提交的操作。
			reload := ui.NewSignal(v.favoritesRevision.Peek())
			ui.Watch(func() int {
				if editor.saving.Get() {
					return editor.savedRevision
				}
				return v.favoritesRevision.Get()
			}, func(revision, _ int) {
				if revision != editor.savedRevision {
					reload.Set(revision)
				}
			})
			result := ui.NewAsync(reload.Get, func(ctx context.Context, _ int) (*favoriteState, error) {
				request, cancel := context.WithTimeout(ctx, 12*time.Second)
				defer cancel()
				value, err := requestFavorite(request, id, nil)
				return &value, err
			})
			ui.Watch(result.Get, func(value, _ *favoriteState) {
				editor.value.Set(*value)
				editor.failed.Set(false)
			})
			ui.Watch(editor.failed.Get, func(failed, _ bool) {
				if failed {
					view.Toast("保存喜欢标记失败，请重试")
				}
			})
			liked := func() bool { return editor.value.Get().Liked }
			ui.Button(func() string {
				if liked() {
					return "♥"
				}
				return "♡"
			}).Label(editor.label).Tooltip(editor.label).Checked(liked).Style(style, s.TextColor(func() s.Color {
				color := contentColor()
				if !liked() {
					return color.Alpha(.6)
				}
				return color
			})).Disabled(func() bool {
				return editor.saving.Get() || editor.value.Get().Fixed || v.busy.Get() ||
					ui.IsPending(func() { result.Get() })
			}).OnClick(editor.toggle)
		})
	})
}
