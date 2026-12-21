package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo"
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
				v.songRowWithActions(track, track.subtitle(), command{path: "/player/play", body: map[string]string{"songId": track.ID, "scope": "favorites"}}, true)
			}).RowHeight(songRowHeight).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Padding(0, 12)).TrackScroll(scroll)
		})
	})
}

func (v *screen) onlineLikedSongs(pageIDs func() string) func(string) bool {
	pages := ui.NewMemo(pageIDs)
	type requestKey struct {
		pages    string
		revision int
	}
	type likedPage struct {
		pages string
		ids   map[string]bool
	}
	liked := ui.NewSignalFunc(likedPage{}, nil)
	result := ui.NewAsync(func() requestKey {
		return requestKey{pages.Get(), v.favoritesRevision.Get()}
	}, func(ctx context.Context, key requestKey) (likedPage, error) {
		page := likedPage{pages: key.pages}
		if key.pages == "" {
			return page, nil
		}
		request, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		var data struct{ LikedIDs []string }
		if err := call(request, "/explore/search-favorites", map[string][]string{"pageIds": strings.Split(key.pages, ",")}, &data); err != nil {
			return page, nil
		}
		page.ids = make(map[string]bool, len(data.LikedIDs))
		for _, id := range data.LikedIDs {
			page.ids[id] = true
		}
		return page, nil
	})
	ui.WatchFunc(result.Get, func(page, _ likedPage) { liked.Set(page) }, nil)
	return func(id string) bool {
		page := liked.Get()
		return page.pages == pages.Get() && page.ids[id]
	}
}

type favoriteState struct{ Liked, Fixed bool }

func requestFavorite(ctx context.Context, id string, liked *bool) (favoriteState, error) {
	body := map[string]any{"songId": id}
	if liked != nil {
		body["liked"] = *liked
	}
	var result favoriteState
	err := call(ctx, "/library/favorite", body, &result)
	return result, err
}

type favoriteEditor struct {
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

func (v *screen) editFavorite(id string, initial favoriteState, onSaved func()) favoriteEditor {
	ctx, stop := context.WithCancel(context.Background())
	ui.OnCleanup(stop)
	view := ui.Current()
	editor := favoriteEditor{value: ui.NewSignal(initial), saving: ui.NewSignal(false), failed: ui.NewSignal(false)}
	editor.toggle = func() {
		if editor.saving.Peek() || editor.value.Peek().Fixed || v.busy.Peek() {
			return
		}
		editor.saving.Set(true)
		editor.failed.Set(false)
		before := editor.value.Peek().Liked
		liked := !editor.value.Peek().Liked
		go func() {
			request, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			result, err := requestFavorite(request, id, &liked)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				editor.saving.Set(false)
				if err != nil {
					editor.failed.Set(true)
					return
				}
				editor.value.Set(result)
				v.favoritesRevision.Set(v.favoritesRevision.Get() + 1)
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
		editor := v.editFavorite(id, initial, onSaved)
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
			result := ui.NewAsync(v.favoritesRevision.Get, func(ctx context.Context, _ int) (favoriteState, error) {
				request, cancel := context.WithTimeout(ctx, 12*time.Second)
				defer cancel()
				return requestFavorite(request, id, nil)
			})
			ui.Dynamic(func() {
				editor := v.editFavorite(id, result.Get(), nil)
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
	})
}
