package main

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func queueButton(glyph float32, open func()) {
	mediaButton(func() string { return "播放队列" }, func() *ui.SVG { return queueIcon }, 40, glyph,
		func() bool { return false }, open)
}

func (v *screen) librarySongRow(track song, playAction command) {
	v.songRowWithActions(track, track.subtitle(), playAction, !strings.HasPrefix(track.ID, "online:"))
}

func (v *screen) songRowWithActions(track song, subtitle string, playAction command, liked bool) {
	row := ui.Row().Style(s.Width(s.Fill), s.Height(songRowHeight), s.Align(s.Center), s.Gap(4))
	if runtime.GOOS == "windows" {
		view := ui.Current()
		row.ContextMenu(func(menu *ui.Menu) {
			menu.Item("播放").Disabled(v.busy.Peek()).OnClick(func() { v.send(playAction) })
			menu.Item("复制歌曲名").OnClick(func() { view.WriteClipboard(track.Title) })
			menu.Separator()
			menu.Item("更多操作").OnClick(func() { v.songMenu.Set(&songActions{track: track}) })
		})
	}
	row.Children(func() {
		ui.Box().Style(s.Grow(1), s.Width(0)).Children(func() {
			v.songRowWithDetails(track, subtitle, playAction,
				func() bool { return v.playerStatus().SongID == track.ID }, false, func() bool { return liked }, "")
		})
		v.songMoreButton(track)
	})
}

func (v *screen) songMoreButton(track song) {
	v.songActionButton(songActions{track: track})
}

type songActions struct {
	track                 song
	onlineSearch          bool
	dismissRecommendation func()
	feedbackBusy          func() bool
}

func (v *screen) songActionButton(actions songActions) {
	ui.Button("").Label("更多操作："+actions.track.label()).Style(flatControl(), s.Width(42), s.Height(42)).
		OnClick(func() { v.songMenu.Set(&actions) }).Children(func() {
		ui.Icon(moreIcon).Style(s.FontSize(18), s.TextColor(s.Palette.Text))
	})
}

func songActionStyle() s.Attr {
	return s.Of(flatControl(), s.Width(s.Fill), s.Height(46), s.Justify(s.Start), s.Padding(0, 12), s.FontSize(15))
}

func (v *screen) songActionsSheet(router *ui.Router) {
	safe := ui.Current().SafeArea()
	ui.Watch(router.Path, func(path, previous string) {
		if previous != "" && path != previous {
			v.songMenu.Set(nil)
		}
	})
	ui.DynamicOn(v.songMenu.Get, func(actions *songActions) {
		if actions == nil {
			return
		}
		track := actions.track
		open := ui.NewSignal(true)
		queued := func() bool { return slices.Contains(v.player.Peek().Queue, track.ID) }
		closeSheet := func() {
			if v.songMenu.Peek() == actions {
				v.songMenu.Set(nil)
			}
		}
		ui.Watch(open.Get, func(visible, _ bool) {
			if !visible {
				closeSheet()
			}
		})
		view := ui.Current()
		requested := ui.NewSignal(false)
		queueError := ui.NewSignal("")
		ui.Watch(v.busy.Get, func(busy, _ bool) {
			if busy || !requested.Peek() || v.songMenu.Peek() != actions {
				return
			}
			requested.Set(false)
			if err := v.commandError.Peek(); err != "" {
				queueError.Set(err)
				return
			}
			if !queued() {
				queueError.Set("添加到播放队列失败，请重试")
				return
			}
			view.Toast("已添加到播放队列")
			closeSheet()
		})
		ui.DialogBase(open, func(backdrop, panel ui.Element) {
			backdrop.Style(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.End), s.Background(s.RGBA(0, 0, 0, 0.4)))
			panel.Label("歌曲操作").Style(s.Direction(s.Vertical), s.Width(s.Fill), s.MaxWidth(560),
				s.Background(s.Palette.Surface), s.Radius(24, 24, 0, 0), s.Padding(12, 12, 16), s.Gap(8),
				s.PaddingBottom(func() float32 { return 16 + safe.Get().Bottom }),
				songSheetMotion, s.Enter(s.Y(32), s.Opacity(0)), s.Exit(s.Y(32), s.Opacity(0))).Children(func() {
				songActionHeader(track, closeSheet, func() {
					coverID := ""
					if track.HasCover {
						coverID = track.ID
					}
					coverTile(coverID, 44, 8, "♪")
				})
				ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Background), s.Radius(12)).Children(func() {
					if strings.HasPrefix(track.ID, "online:") {
						v.favoriteSongAction(track.ID, closeSheet)
						downloadSongAction(router, track.ID, closeSheet)
					} else {
						scrapeSongAction(router, track.ID, closeSheet)
					}
					if !actions.onlineSearch && actions.dismissRecommendation == nil {
						ui.Button("添加到播放队列").Style(songActionStyle()).Disabled(v.busy.Get).OnClick(func() {
							if v.busy.Peek() {
								return
							}
							if queued() {
								closeSheet()
								view.Toast("已在播放队列中")
								return
							}
							v.commandError.Set("")
							queueError.Set("")
							requested.Set(true)
							v.send(addToQueue(track))
						})
					}
					if actions.dismissRecommendation != nil {
						ui.Button("无感").Label("对这首推荐歌曲不感兴趣").Style(songActionStyle()).
							Disabled(actions.feedbackBusy).OnClick(func() {
							closeSheet()
							actions.dismissRecommendation()
						})
					}
				})
				ui.Dynamic(func() { chartMessage(queueError.Get()) })
			})
		})
	})
}

func songActionHeader(track song, closeSheet, showCover func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Padding(4, 4)).Children(func() {
		showCover()
		title, artist := track.Title, track.Artist
		if title == "" {
			title = track.ID
		}
		if strings.TrimSpace(artist) == "" {
			artist = "未知歌手"
		}
		subtitle := artist
		if track.Album != "" {
			subtitle += " - " + track.Album
		}
		ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(2)).Children(func() {
			ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.MaxLines(2))
			ui.Text(subtitle).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
		})
		ui.Button("关闭").Style(flatControl()).OnClick(closeSheet)
	})
}

func scrapeSongAction(router *ui.Router, id string, onQueued func()) {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	view := ui.Current()
	busy := ui.NewSignal(false)
	status := ui.NewSignal("")
	ui.Button("添加到刮削队列").Style(songActionStyle()).Disabled(busy.Get).OnClick(func() {
		busy.Set(true)
		status.Set("")
		go func() {
			request, stop := context.WithTimeout(ctx, 15*time.Second)
			defer stop()
			var result scrapeSnapshot
			err := call(request, scrapePath, map[string]string{"action": "enqueue", "id": id}, &result)
			view.Post(func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				if err != nil {
					status.Set(err.Error())
					return
				}
				view.ToastAction("已加入待刮削队列", "查看刮削", func() {
					if router.Path() != "/scrape" {
						router.Push("/scrape")
					}
				})
				onQueued()
			})
		}()
	})
	ui.Dynamic(func() { chartMessage(status.Get()) })
}

func playerPanelGap(height float32) float32 {
	switch {
	case height <= 520:
		return 2
	case height <= 720:
		return 4
	default:
		return 14
	}
}

func (v *screen) playerControls(id string, position func() int64, openQueue func(), wide bool) {
	viewport := ui.Current().Size()
	controlSize, iconSize := float32(48), float32(28)
	if wide {
		controlSize, iconSize = 42, 26
	}
	gap := func() float32 {
		size := viewport.Get()
		switch {
		case wide:
			return min(44, max(20, size.Width*.05))
		case size.Height <= 520:
			return min(16, max(10, size.Width*.035))
		case size.Height <= 720:
			return min(20, max(12, size.Width*.04))
		default:
			return min(44, max(24, size.Width*.1))
		}
	}
	playback := func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(gap)).Children(func() {
			mediaButton(func() string { return "上一首" }, func() *ui.SVG { return previousIcon }, controlSize, iconSize, v.busy.Get, func() { v.send(control("previous")) })
			mediaButton(v.playPauseLabel, v.playPauseIcon, controlSize, iconSize, v.busy.Get, func() { v.send(control("toggle")) })
			mediaButton(func() string { return "下一首" }, func() *ui.SVG { return nextIcon }, controlSize, iconSize, v.busy.Get, func() { v.send(control("next")) })
		})
	}
	actions := func() {
		queueButton(20, openQueue)
		mediaButton(func() string { return "更多歌曲操作" }, func() *ui.SVG { return moreIcon }, 40, 20, v.busy.Get, func() {
			if track := v.currentTrack(); track.ID == id {
				v.songMenu.Set(&songActions{track: track})
			}
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(func() float32 {
		if wide {
			return 6
		}
		return playerPanelGap(viewport.Get().Height)
	}), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			v.seekBar(id, position)
		})
		bar := s.Of(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween))
		if wide {
			ui.Row().Style(bar).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(v.playbackModeButtons)
				playback()
				ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(actions)
			})
			return
		}
		playback()
		ui.Row().Style(bar, s.MaxWidth(func() float32 {
			switch height := viewport.Get().Height; {
			case height <= 520:
				return 260
			case height <= 720:
				return 280
			default:
				return 320
			}
		})).Children(func() {
			v.playbackModeButtons()
			actions()
		})
	})
}

func (v *screen) playbackModeButtons() {
	repeatOne := func() bool { return v.playerStatus().RepeatMode == "one" }
	mediaButton(func() string {
		if repeatOne() {
			return "单曲循环，点击切换为列表循环"
		}
		return "列表循环，点击切换为单曲循环"
	}, func() *ui.SVG {
		if repeatOne() {
			return repeatOneIcon
		}
		return repeatIcon
	}, 40, 20, v.busy.Get, func() {
		mode := "one"
		if repeatOne() {
			mode = "all"
		}
		v.send(command{path: "/player/repeat", body: map[string]string{"mode": mode}})
	})
	shuffle := func() bool { return v.playerStatus().ShuffleEnabled }
	mediaButton(func() string {
		if shuffle() {
			return "随机播放，点击切换为顺序播放"
		}
		return "顺序播放，点击切换为随机播放"
	}, func() *ui.SVG {
		if shuffle() {
			return shuffleIcon
		}
		return orderIcon
	}, 40, 20, v.busy.Get, func() {
		v.send(command{path: "/player/shuffle", body: map[string]bool{"enabled": !shuffle()}})
	})
}

func progressFraction(position, duration int64) float64 {
	if duration <= 0 {
		return 0
	}
	return min(1, max(0, float64(position)/float64(duration)))
}

func seekPosition(fraction float64, duration int64) int64 {
	return int64(math.Round(min(1, max(0, fraction)) * float64(max(0, duration))))
}

func playerClock(ms int64) string {
	return formatPlayerSeconds(max(0, ms) / 1000)
}

func formatPlayerSeconds(seconds int64) string {
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

// 滑块保留逐帧精度，时间文字只在跨秒时更新。
func playerClockText(position func() int64) func() string {
	seconds := ui.NewMemo(func() int64 { return max(0, position()) / 1000 })
	return func() string { return formatPlayerSeconds(seconds.Get()) }
}

func (v *screen) seekBar(id string, position func() int64) {
	value := ui.NewSignal(0.0)
	dragging := ui.NewSignal(false)
	var synced float64
	var dragDuration int64
	view := ui.Current()
	viewport := view.Size()
	spanHeight := func() float32 {
		if viewport.Get().Height <= 520 {
			return 18
		}
		return 20
	}
	tint := func() s.Color { return view.Theme().Resolve(s.Palette.Text) }
	syncPlayer := func(fraction float64) {
		synced = fraction
		value.Set(synced)
	}
	seek := func(fraction float64, duration int64) {
		if duration > 0 && !v.busy.Get() && v.player.Peek().SongID == id {
			ms := seekPosition(fraction, duration)
			v.send(command{path: "/player/seek", body: map[string]any{"songId": id, "positionMs": ms}})
		}
	}
	ui.Watch(func() float64 {
		if dragging.Get() || v.busy.Get() {
			return -1
		}
		return progressFraction(position(), v.playerStatus().DurationMs)
	}, func(fraction, _ float64) {
		if fraction >= 0 {
			syncPlayer(fraction)
		}
	})
	// 键盘和辅助功能会直接改变滑块值，因此也走寻址；轮询回填的值不发送。
	ui.Watch(value.Get, func(value, _ float64) {
		if !dragging.Get() && value != synced {
			seek(value, v.player.Peek().DurationMs)
		}
	})
	ui.SliderBase(value, 0.0, 1.0).Label("播放进度").DragAxis(s.Horizontal).
		Disabled(func() bool { return v.busy.Get() || v.playerStatus().DurationMs <= 0 }).
		Style(s.Width(s.Fill), s.Height(spanHeight), s.Justify(s.Center)).OnPointer(func(event ui.PointerEvent) {
		if event.Button != 0 {
			return
		}
		switch event.Kind {
		case ui.PointerPress:
			dragDuration = v.player.Peek().DurationMs
			dragging.Set(true)
		case ui.PointerRelease:
			if dragging.Get() {
				seek(value.Get(), dragDuration)
				dragging.Set(false)
			}
		case ui.PointerCancel:
			syncPlayer(progressFraction(position(), v.player.Peek().DurationMs))
			dragging.Set(false)
		}
	}).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(4), s.Radius(2),
			s.Background(func() s.Color { return tint().Alpha(.25) })).Children(func() {
			ui.Box().Style(s.Height(s.Fill), s.Radius(2), s.Background(tint),
				s.Width(func() s.Length { return s.Percent(float32(value.Get() * 100)) }))
		})
	})
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Padding(2, 0, 0),
		s.TextColor(func() s.Color { return tint().Alpha(.68) }), s.FontSize(12), s.FontFeatures("tnum")).Children(func() {
		ui.Text(playerClockText(func() int64 {
			if dragging.Get() {
				return seekPosition(value.Get(), dragDuration)
			}
			if duration := v.playerStatus().DurationMs; duration > 0 {
				return seekPosition(value.Get(), duration)
			}
			return position()
		}))
		ui.DynamicOn(v.playbackLoading, func(loading bool) {
			if loading {
				ui.Text("正在加载歌曲").Style(s.TextColor(s.Palette.TextMuted))
			}
		})
		ui.Text(func() string {
			if duration := v.playerStatus().DurationMs; duration > 0 {
				return playerClock(duration)
			}
			return "--:--"
		})
	})
}

var songSheetMotion = ui.Animate(&ui.Transition{Pose: true, Opacity: true, Animation: playerMotion})

// 短队列只索引需要的编号，长队列用完整索引以便重排时复用。
func queueLibraryIndex(data *library, subset []string) map[string]*song {
	if data == nil {
		return nil
	}
	if subset != nil {
		byID := make(map[string]*song, len(subset))
		for _, id := range subset {
			byID[id] = nil
		}
		for i := range data.Songs {
			track := &data.Songs[i]
			if _, wanted := byID[track.ID]; wanted {
				byID[track.ID] = track
			}
		}
		return byID
	}
	byID := make(map[string]*song, len(data.Songs))
	for i := range data.Songs {
		track := &data.Songs[i]
		byID[track.ID] = track
	}
	return byID
}

// 进度轮询沿用同一个只读快照。重排、增删或切换来源后仍按完整顺序比较。
func sameQueueIDs(a, b []string) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0] || slices.Equal(a, b))
}

func (v *screen) queueSheet(open *ui.Signal[bool]) {
	safe := ui.Current().SafeArea()
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.End), s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Label("播放队列").Style(s.Direction(s.Vertical), s.Width(s.Fill), s.MaxWidth(560), s.Height(s.Percent(75)),
			s.Background(s.Palette.Surface), s.Radius(24, 24, 0, 0), s.Padding(12), s.Gap(8),
			s.PaddingBottom(func() float32 { return 12 + safe.Get().Bottom }),
			songSheetMotion, s.Enter(s.Y(32), s.Opacity(0)), s.Exit(s.Y(32), s.Opacity(0))).Children(func() {
			ids := ui.NewMemoFunc(func() []string { return v.player.Get().Queue }, sameQueueIDs)
			currentIndex := ui.NewMemo(func() int { return v.player.Get().currentQueueIndex() })
			confirmClear := ui.NewSignal[*[]string](nil)
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(0, 8)).Children(func() {
				ui.Text("播放队列").Style(s.FontSize(20), s.FontWeight(s.Semibold), s.Grow(1))
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(0, 8)).Children(func() {
				ui.Text(func() string { return fmt.Sprintf("%d / %d", currentIndex.Get()+1, len(ids.Get())) }).
					Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				ui.Button("清除").Label("清空播放队列").Style(flatControl()).Disabled(func() bool {
					return v.busy.Get() || len(ids.Get()) == 0
				}).OnClick(func() {
					snapshot := slices.Clone(ids.Get())
					confirmClear.Set(&snapshot)
				})
			})
			ui.DialogFor(confirmClear, func(snapshot *[]string, prompt ui.Element) {
				prompt.Label("清空播放队列").Style(s.Width(s.Fill), s.MaxWidth(380), s.Padding(24), s.Radius(24), s.Gap(12)).
					Children(func() {
						ui.Text("清空播放队列").Style(s.FontSize(20), s.FontWeight(s.Semibold))
						ui.Text("确定清空播放队列吗？").Style(s.TextColor(s.Palette.TextMuted))
						ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							actionSize := s.Of(s.Width(0), s.Grow(1), s.Height(44))
							ui.Button("取消").Style(actionSize).OnClick(func() { confirmClear.Set(nil) }).AutoFocus()
							ui.PrimaryButton("确定").Label("确定清空播放队列").Style(actionSize).Disabled(func() bool {
								return v.busy.Get() || len(ids.Get()) == 0
							}).OnClick(func() {
								v.send(command{path: "/player/queue-clear", body: map[string][]string{"expected": *snapshot}})
								confirmClear.Set(nil)
							})
						})
					})
			})
			ui.Dynamic(func() {
				message := v.commandError.Get()
				if message == "" {
					message = v.playerStatus().PlaybackError
				}
				if message != "" {
					ui.Text(message).Style(s.Width(s.Fill), s.MaxLines(2))
				}
			})
			subset := ui.NewMemoFunc(func() []string {
				queue, data := ids.Get(), v.songs.Get()
				if data == nil || len(queue)*2 >= len(data.Songs) {
					return nil
				}
				return queue
			}, slices.Equal)
			emptyQueue := ui.NewMemo(func() bool { return len(ids.Get()) == 0 })
			tracks := ui.NewMemoFunc(func() map[string]*song {
				if emptyQueue.Get() {
					return nil
				}
				return queueLibraryIndex(v.songs.Get(), subset.Get())
			}, nil)
			fetchedTracks := queueTrackCache(ids.Get, tracks.Get, loadQueueTracks)
			ui.DynamicOn(emptyQueue.Get, func(empty bool) {
				if empty {
					ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Text("空空如也~").Style(s.TextColor(s.Palette.TextMuted))
					})
					return
				}
				v.queueList(ids.Get, currentIndex.Get, func(id string) song {
					state := v.playerStatus()
					if state.SongID == id && state.HasSong {
						return state.Song
					}
					if track := tracks.Get()[id]; track != nil {
						return *track
					}
					if track, ok := fetchedTracks.Get()[id]; ok {
						return track
					}
					if track, ok := v.queueAdded[id]; ok {
						return track
					}
					return song{ID: id, Title: "未知曲目"}
				})
			})
		})
	})
}

// 同一首歌可多次入队。其他歌曲插入或移除时，已有行仍能沿用原来的键。
type queueRowKey struct {
	id         string
	occurrence int
}

func queueRowKeys(ids []string) []queueRowKey {
	keys := make([]queueRowKey, len(ids))
	seen := make(map[string]int, len(ids))
	for i, id := range ids {
		keys[i] = queueRowKey{id, seen[id]}
		seen[id]++
	}
	return keys
}

func (v *screen) queueList(ids func() []string, currentIndex func() int, lookup func(string) song) {
	ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Height(0)).Children(func() {
		keys := ui.NewMemoFunc(func() []queueRowKey { return queueRowKeys(ids()) }, nil)
		current := ui.NewMemo(func() queueRowKey {
			rows, index := keys.Get(), currentIndex()
			if index < 0 || index >= len(rows) {
				return queueRowKey{occurrence: -1}
			}
			return rows[index]
		})
		list := ui.List(keys, func(key queueRowKey) queueRowKey { return key }, func(key queueRowKey, _ ui.ListRow) {
			ui.DynamicOn(func() song { return lookup(key.id) }, func(track song) {
				if track.ID == "" {
					return
				}
				send := func(path string) {
					// 行移动后，点击可能早于布局更新，按最新队列定位同一次入队。
					index := slices.Index(keys.Get(), key)
					if index < 0 {
						return
					}
					v.send(command{path: path, body: map[string]any{"songId": key.id, "index": index}})
				}
				ui.Row().Style(s.Width(s.Fill), s.Height(64), s.Align(s.Center), s.Gap(4)).Children(func() {
					ui.Box().Style(s.Grow(1), s.Width(0)).Children(func() {
						artist, album := track.Artist, track.Album
						if strings.TrimSpace(artist) == "" {
							artist = "未知艺术家"
						}
						if strings.TrimSpace(album) == "" {
							album = "未知专辑"
						}
						v.songRowButton(track, artist+" - "+album, func() { send("/player/queue-play") }, func() bool {
							return current.Get() == key
						}, false, func() bool { return false }, "")
					})
					mediaButton(func() string { return "从队列移除 " + track.label() }, func() *ui.SVG { return titleCloseIcon }, 36, 18,
						v.busy.Get, func() { send("/player/queue-remove") })
				})
			})
		}).RowHeight(songRowHeight).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 0, 16))
		scroll := ui.NewScrollState()
		list.TrackScroll(scroll)
		currentSongJump(list, scroll, currentIndex, nil)
	})
}

// 播放时钟和队列由各自的控件订阅。曲目信息按值比较，避免重复解码产生的新指针触发刷新。
type playerStatus struct {
	SongID                                 string
	Song                                   song
	HasSong                                bool
	IsPlaying, IsBuffering, ShuffleEnabled bool
	RepeatMode, PlaybackError              string
	DurationMs, TagsRevision               int64
}

func statusOf(p state) playerStatus {
	status := playerStatus{SongID: p.SongID, IsPlaying: p.IsPlaying, IsBuffering: p.IsBuffering,
		ShuffleEnabled: p.ShuffleEnabled, RepeatMode: p.RepeatMode, PlaybackError: p.PlaybackError,
		DurationMs: p.DurationMs, TagsRevision: p.TagsRevision}
	if p.Song != nil {
		status.Song, status.HasSong = *p.Song, true
	}
	return status
}

func (v *screen) bindPlayerStatus() {
	v.statusView = ui.NewMemo(func() playerStatus { return statusOf(v.player.Get()) }).Get
	// 曲库查找只依赖曲目来源，播放时钟、暂停和缓冲变化不应重复扫描。
	source := ui.NewMemo(v.currentTrackSource)
	v.trackView = ui.NewMemo(func() song { return v.resolveTrack(source.Get()) }).Get
}

func (v *screen) playerStatus() playerStatus {
	if v.statusView != nil {
		return v.statusView()
	}
	return statusOf(v.player.Get())
}
