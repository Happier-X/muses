package main

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type collection struct {
	ID, Title, Artist, Name, CoverSongID string
	SongCount, Year                    int
}

func (c collection) cardTitle() string {
	if c.Name != "" {
		return c.Name
	}
	return c.Title
}

func (c collection) cardSubtitle() string {
	if c.Name != "" {
		return fmt.Sprintf("%d 首歌曲", c.SongCount)
	}
	parts := []string{fmt.Sprintf("%d 首", c.SongCount)}
	if c.Year > 0 {
		parts = append(parts, strconv.Itoa(c.Year))
	}
	if c.Artist != "" {
		parts = append(parts, c.Artist)
	}
	return strings.Join(parts, " ")
}

func (c collection) label() string {
	if c.Name != "" {
		return c.Name
	}
	if c.Artist != "" {
		return c.Title + " · " + c.Artist
	}
	return c.Title
}

type collectionSelection struct {
	field, id, title string
}

func (scope collectionSelection) playArgs(id string) map[string]string {
	args := map[string]string{"songId": id}
	if scope.id != "" {
		args[scope.field] = scope.id
	}
	return args
}

func (v *screen) shuffleSongsButton(songs func() []song, count func() string, scope collectionSelection) {
	ui.Button("").Label(func() string { return "随机播放全部歌曲，" + count() }).Style(flatControl(), s.FontSize(16)).Disabled(func() bool {
		return v.busy.Get() || len(songs()) == 0
	}).OnClick(func() {
		if tracks := songs(); len(tracks) > 0 {
			first := tracks[rand.IntN(len(tracks))]
			args := scope.playArgs(first.ID)
			args["shuffle"] = "true"
			v.send(command{"/player/play", args})
		}
	}).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Icon(shuffleIcon).Style(s.FontSize(16))
			ui.Text(count).Style(s.SingleLine(true))
		})
	})
}

func (v *screen) librarySongsList(results func() []song, playArgs func(string) any, scroll *ui.ScrollState, bindRefresh func(ui.Element)) {
	v.songListWithJump(results, func(track song) {
		v.librarySongRow(track, command{"/player/play", playArgs(track.ID)})
	}, scroll, func(list *ui.ListElement[song, string]) { bindRefresh(list.Element) })
}

func libraryRefreshPlaceholder(text func() string, bindRefresh func(ui.Element)) {
	scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Align(s.Center), s.Justify(s.Center))
	bindRefresh(scroll)
	scroll.Children(func() {
		ui.Text(text).Style(s.Width(s.Fill), s.Padding(16), s.TextAlign(s.Center), s.TextColor(s.Palette.TextMuted))
	})
}

func (v *screen) songListWithJump(results func() []song, row func(song), scroll *ui.ScrollState, configure func(*ui.ListElement[song, string])) {
	ui.Box().Style(s.Grow(1), s.Height(0), s.Width(s.Fill)).Children(func() {
		list := ui.List(results, func(t song) string { return t.ID }, func(t song, _ ui.ListRow) {
			row(t)
		}).RowHeight(songRowHeight).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 12, 16))
		list.TrackScroll(scroll)
		if configure != nil {
			configure(list)
		}
		currentID := ui.NewMemo(func() string { return v.player.Get().SongID })
		currentIndex := ui.NewMemo(func() int {
			id := currentID.Get()
			return slices.IndexFunc(results(), func(track song) bool { return track.ID == id })
		})
		currentSongJump(list, scroll, currentIndex.Get, false)
	})
}

var currentSongIcon = playbackIcon("M11 2h2v2.1a8 8 0 0 1 6.9 6.9H22v2h-2.1a8 8 0 0 1-6.9 6.9V22h-2v-2.1a8 8 0 0 1-6.9-6.9H2v-2h2.1A8 8 0 0 1 11 4.1z M12 6a6 6 0 1 0 0 12 6 6 0 0 0 0-12z M12 9a3 3 0 1 1 0 6 3 3 0 0 1 0-6z")

func currentSongJump[T any, K comparable](list *ui.ListElement[T, K], scroll *ui.ScrollState, currentIndex func() int, centerOnOpen bool) {
	if centerOnOpen {
		if index := ui.Untrack(currentIndex); index >= 0 {
			list.ScrollTo(index, s.Center)
		}
	}
	viewport := list.Size()
	view := ui.Current()
	settled := ui.NewSignal(true)
	cancelSettle := func() {}
	ui.OnCleanup(func() { cancelSettle() })
	type scrollPosition struct {
		offset float32
		moving bool
	}
	ui.Watch(func() scrollPosition {
		return scrollPosition{offset: scroll.Y(), moving: scroll.Scrolling()}
	}, func(position, previous scrollPosition) {
		if position == previous {
			return
		}
		cancelSettle()
		settled.Set(false)
		if !position.moving {
			cancelSettle = view.After(300*time.Millisecond, func() { settled.Set(true) })
		}
	})
	ui.DynamicOn(func() bool {
		index, height := currentIndex(), viewport.Get().Height
		if index < 0 || height <= 0 || !settled.Get() {
			return false
		}
		start := float32(index * songRowHeight)
		top := scroll.Y()
		return start+songRowHeight <= top || start >= top+height
	}, func(visible bool) {
		if visible {
			ui.Button("").Label("跳转到当前播放").Style(flatControl(), s.Position(s.Absolute), s.Right(16), s.Bottom(16),
				s.Background(s.Palette.Surface), s.Radius(22), s.Size(44), s.Padding(0), s.Align(s.Center), s.Justify(s.Center), dockShadow).OnClick(func() {
				if index := currentIndex(); index >= 0 {
					if view.Preferences().ReduceMotion {
						list.ScrollTo(index, s.Center)
					} else {
						list.ScrollTo(index, s.Center, ui.Smooth)
					}
				}
			}).Children(func() {
				ui.Icon(currentSongIcon).Style(s.FontSize(20), s.TextColor(s.Palette.TextMuted))
			})
		}
	})
}

var libraryCategories = []struct{ path, label string }{
	{"/", "歌曲"},
	{"/albums", "专辑"},
	{"/artists", "艺术家"},
}

func libraryHeader(router *ui.Router, path string, search func()) {
	current := libraryCategories[0].label
	for _, category := range libraryCategories {
		if category.path == path {
			current = category.label
			break
		}
	}
	selected := ui.NewSignal(path)
	ui.Row().Style(s.Width(s.Fill), s.Height(52), s.Shrink(0), s.Padding(0, 16, 0, 26), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text("曲库").Style(s.FontSize(20), s.FontWeight(s.Semibold), s.Grow(1))
		if search != nil {
			mediaButton(func() string { return "搜索曲库歌曲" }, func() *ui.SVG { return dockSearchIcon },
				40, 20, func() bool { return false }, search)
		}
		picker := ui.SelectBase(selected)
		picker.Trigger.Label("切换曲库分类，当前为"+current).Style(flatControl(), s.MinWidth(40), s.Height(40), s.Padding(0, 8), s.Radius(20)).
			OnChange(func() {
				next := selected.Peek()
				selected.Set(path)
				if router.Path() == path && next != path {
					router.Replace(next)
				}
			}).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Text(current).Style(s.FontSize(17), s.SingleLine(true))
				ui.Icon(chevronRightIcon).Style(s.FontSize(20), s.Rotate(90))
			})
		})
		picker.Popup(func(panel ui.Element) {
			panel.Style(s.Direction(s.Vertical), s.MinWidth(132), s.Padding(4), s.Radius(14), s.Background(s.Palette.Surface),
				s.Overflow(s.ScrollY), dockShadow)
			for _, category := range libraryCategories {
				picker.Item(category.path).Label(category.label).
					Style(s.Width(s.Fill), s.Height(40), s.Padding(0, 12), s.Radius(10), s.Align(s.Center),
						s.Justify(s.SpaceBetween), s.Focused(s.Background(s.Palette.SurfaceHover))).Children(func() {
					ui.Text(category.label).Style(s.FontSize(16))
					if category.path == path {
						ui.Text("✓").Style(s.TextColor(s.Palette.Accent))
					}
				})
			}
		}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4})
	})
}

func librarySearchToolbar(query *ui.Signal[string], placeholder func() string, cancel func(), scan localMusicScan) {
	ui.Row().Style(s.Width(s.Fill), s.Height(44), s.Shrink(0), s.Align(s.Center), s.Padding(0, 16), s.Gap(8)).Children(func() {
		ui.SearchField(query).Placeholder(placeholder).OnTextKey(func(key ui.TextKey) bool {
			if key.Key != ui.KeyEscape || key.Mods != 0 {
				return false
			}
			cancel()
			return true
		}).Label("搜索曲库歌曲").Style(s.Width(0), s.Grow(1), s.Height(44), s.FontSize(16),
			s.Background(s.Palette.Surface), s.BorderWidth(0), s.Radius(22)).AutoFocus()
		ui.Button("取消").Label("取消曲库搜索").Style(flatControl(), s.Height(40), s.Shrink(0)).OnClick(cancel)
		mediaButton(func() string { return "扫描并刷新曲库" }, func() *ui.SVG { return refreshIcon }, 40, 20, scan.busy, scan.refresh)
	})
}

func loadCollections(ctx context.Context, path string) ([]collection, error) {
	var result struct{ Albums, Artists []collection }
	err := call(ctx, "/library"+path, nil, &result)
	if path == "/albums" {
		return result.Albums, err
	}
	return result.Artists, err
}

func browseCollections(router *ui.Router, selected *ui.Signal[collectionSelection], path, title, field string, scan localMusicScan, scroll *ui.ScrollState) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, 16), s.Justify(s.End)).Children(func() {
		ui.Button("刷新").Label("扫描并刷新曲库").Style(flatControl()).Disabled(scan.busy).OnClick(scan.refresh)
	})
	scan.showStatus()
	ui.DynamicOn(func() bool { return router.Path() == path }, func(visible bool) {
		if !visible {
			return
		}
		items := ui.NewSignalFunc([]collection(nil), nil)
		status := ui.NewSignal("")
		loaded := ui.NewSignal(false)
		type collectionGridResult struct {
			items []collection
			err   string
		}
		result := ui.NewAsync(scan.revision.Get, func(ctx context.Context, _ int) (collectionGridResult, error) {
			request, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			data, err := loadCollections(request, path)
			return collectionGridResult{items: data, err: message(err)}, nil
		})
		ui.WatchFunc(result.Get, func(data, _ collectionGridResult) {
			status.Set(data.err)
			loaded.Set(true)
			if data.err == "" {
				items.Set(data.items)
			}
		}, nil)
		ui.DynamicOn(func() bool { return status.Get() != "" }, func(failed bool) {
			if failed {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(0, 16), s.Gap(8)).Children(func() {
					ui.Text(status.Get).Style(s.Width(0), s.Grow(1), s.MaxLines(2), s.TextColor(s.Palette.TextMuted))
					ui.Button("重试").Style(flatControl()).OnClick(func() { ui.Refresh(result) })
				})
			}
		})
		ui.DynamicOn(func() bool { return len(items.Get()) > 0 }, func(hasCards bool) {
			if !hasCards {
				libraryRefreshPlaceholder(func() string {
					if !loaded.Get() {
						return "正在加载…"
					}
					if status.Get() != "" {
						return ""
					}
					return "暂无" + title
				}, scan.bindRefresh)
				return
			}
			open := func(item collection) {
				selected.Set(collectionSelection{field: field, id: item.ID, title: item.label()})
				router.Push("/collection")
			}
			const gap, padding = 16, 16
			artist := field == "artistId"
			alignment := s.Start
			if artist {
				alignment = s.Center
			}
			coverSize := ui.NewSignal[float32](116)
			radius := func() float32 {
				if artist {
					return coverSize.Get() / 2
				}
				return 8
			}
			window := ui.Current().Size()
			grid := ui.GridView(items.Get, func(item collection) string { return item.ID }, func(item collection, cell ui.ListRow) {
				// 卡片自带内边距，网格单元直接铺满，避免封面尺寸和卡片宽度不一致。
				cell.Element().Style(s.Padding(0), s.Radius(0))
				ui.Button("").Label(item.label()).OnClick(func() { open(item) }).Style(flatControl(),
					s.Width(s.Fill), s.Height(s.Fill), s.Radius(12), s.Padding(12), s.Background(s.Palette.Surface)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(12)).Children(func() {
						collectionArtwork(item.CoverSongID, "♪", radius, s.Of(s.Width(s.Fill), s.Height(coverSize.Get), s.Overflow(s.Clip)))
						ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
							ui.Text(item.cardTitle()).Style(s.Width(s.Fill), s.TextAlign(alignment), s.FontSize(17), s.LineHeight(1.3), s.FontWeight(s.Semibold), s.SingleLine(true))
							ui.Text(item.cardSubtitle()).Style(s.Width(s.Fill), s.TextAlign(alignment), s.FontSize(13), s.LineHeight(1.35), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						})
					})
				})
			}).CellSize(140, 194).OnActivate(open).ItemLabel(collection.label).
				Style(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Gap(gap), s.Padding(0, padding, padding, padding))
			scan.bindRefresh(grid.Element)
			grid.TrackScroll(scroll)
			viewport := grid.Size()
			gridWidth := ui.NewMemo(func() float32 { return viewport.Get().Width })
			wide := ui.NewMemo(func() bool { return window.Get().Width >= 768 })
			ui.Effect(func() {
				contentWidth := gridWidth.Get() - 2*padding
				if contentWidth <= gap+2 {
					return
				}
				columns := 2
				minWidth := max(1, float32(int((contentWidth-gap)/2)))
				if wide.Get() {
					minWidth = 180
					columns = max(1, int((contentWidth+gap)/(minWidth+gap)))
				}
				cellWidth := (contentWidth - gap*float32(columns-1)) / float32(columns)
				coverSize.Set(max(1, cellWidth-24))
				// 封面为正方形，额外高度留给标题、歌曲数和间距。
				grid.CellSize(minWidth, cellWidth+54)
			})
		})
	})
}

func (v *screen) collectionDetail(router *ui.Router, selected *ui.Signal[collectionSelection]) {
	ui.DynamicOn(func() collectionSelection {
		if router.Path() != "/collection" {
			return collectionSelection{}
		}
		return selected.Get()
	}, func(scope collectionSelection) {
		if scope.id == "" {
			return
		}
		revision := ui.NewSignal(0)
		loading := ui.NewSignal(true)
		refreshing := ui.NewSignal(false)
		status := ui.NewSignal("")
		songs := ui.NewSignalFunc([]song(nil), nil)
		scroll := ui.NewScrollState()
		refresh := func() {
			if loading.Peek() {
				return
			}
			loading.Set(true)
			refreshing.Set(true)
			revision.Set(revision.Peek() + 1)
		}
		bindRefresh := func(el ui.Element) { el.PullToRefresh(refreshing, refresh) }
		type collectionResult struct {
			library
			err string
		}
		result := ui.NewAsync(revision.Get, func(ctx context.Context, _ int) (collectionResult, error) {
			request, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			var result collectionResult
			result.err = message(collectionSongs(request, scope.field, scope.id, &result.library))
			return result, nil
		})
		ui.WatchFunc(result.Get, func(data, _ collectionResult) {
			status.Set(data.err)
			if data.err == "" {
				songs.Set(data.Songs)
			}
			loading.Set(false)
			refreshing.Set(false)
		}, nil)
		title := scope.title
		if title == "" {
			title = "专辑"
			if scope.field == "artistId" {
				title = "艺术家"
			}
		}
		detailTopBar(router, title, "刷新曲目", loading.Get, refresh)
		ui.DynamicOn(func() bool { return len(songs.Get()) > 0 }, func(hasSongs bool) {
			if !hasSongs {
				refreshablePlaceholder(refreshing, refresh, func() string {
					if loading.Get() {
						return "正在加载…"
					}
					return "暂无曲目"
				}, status.Get)
				return
			}
			ui.Dynamic(func() { chartMessage(status.Get()) })
			ui.Row().Style(s.Width(s.Fill), s.Height(40), s.Padding(0, 16), s.Align(s.Center)).Children(func() {
				v.shuffleSongsButton(songs.Get, func() string { return fmt.Sprintf("%d 首", len(songs.Get())) }, scope)
			})
			v.librarySongsList(songs.Get, func(id string) any { return scope.playArgs(id) }, scroll, bindRefresh)
		})
	})
}
