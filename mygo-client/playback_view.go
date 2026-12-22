package main

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func queueButton(size float32, open func()) {
	mediaButton(func() string { return "播放队列" }, func() *ui.SVG { return queueIcon }, size, 18,
		func() bool { return false }, open)
}

func (v *screen) librarySongRow(track song, playAction command) {
	v.songRowWithActions(track, track.subtitle(), playAction, !strings.HasPrefix(track.ID, "online:"))
}

func (v *screen) songRowWithActions(track song, subtitle string, playAction command, liked bool) {
	ui.Row().Style(s.Width(s.Fill), s.Height(songRowHeight), s.Align(s.Center), s.Gap(4)).Children(func() {
		ui.Box().Style(s.Grow(1), s.Width(0)).Children(func() {
			v.songRowWithDetails(track, subtitle, playAction,
				func() bool { return v.player.Get().SongID == track.ID }, false, func() bool { return liked }, "")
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
		queued := func() bool { return slices.Contains(v.player.Get().Queue, track.ID) }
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
							v.queueAdded[track.ID] = track
							v.send(command{path: "/player/queue-add", body: map[string]string{"songId": track.ID}})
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
	modes := func() { ui.Row().Style(s.Align(s.Center), s.Gap(2)).Children(v.playbackModeButtons) }
	actions := func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(2)).Children(func() {
			queueButton(30, openQueue)
			mediaButton(func() string { return "更多歌曲操作" }, func() *ui.SVG { return moreIcon }, 30, 19, v.busy.Get, func() {
				if track := v.currentTrack(); track.ID == id {
					v.songMenu.Set(&songActions{track: track})
				}
			})
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
		v.playbackErrorActions(id)
		v.seekBar(id, position)
		bar := s.Of(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween))
		if wide {
			ui.Row().Style(bar).Children(func() {
				modes()
				playback()
				actions()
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
			modes()
			actions()
		})
	})
}

func (v *screen) playbackErrorActions(id string) {
	ui.Dynamic(func() {
		current := v.player.Get()
		if current.SongID != id || current.PlaybackError == "" {
			return
		}
		send := func(path string) {
			v.send(command{path: path, body: map[string]string{"songId": id}})
		}
		ui.Row().Label("播放错误").Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4),
			s.Padding(4, 8), s.Radius(8), s.Background(s.Palette.Surface)).Children(func() {
			ui.Text(current.PlaybackError).Style(s.Width(0), s.Grow(1), s.FontSize(13), s.MaxLines(3))
			ui.Button("重试").Style(flatControl()).Disabled(v.busy.Get).OnClick(func() { send("/player/retry") })
			ui.Button("关闭").Label("关闭播放错误").Style(flatControl()).Disabled(v.busy.Get).
				OnClick(func() { send("/player/clear-error") })
		})
	})
}

func (v *screen) playbackModeButtons() {
	repeatOne := func() bool { return v.player.Get().RepeatMode == "one" }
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
	}, 30, 19, v.busy.Get, func() {
		mode := "one"
		if repeatOne() {
			mode = "all"
		}
		v.send(command{path: "/player/repeat", body: map[string]string{"mode": mode}})
	})
	shuffle := func() bool { return v.player.Get().ShuffleEnabled }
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
	}, 30, 19, v.busy.Get, func() {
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
	seconds := max(0, ms) / 1000
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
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
	syncPlayer := func() {
		synced = progressFraction(position(), v.player.Get().DurationMs)
		value.Set(synced)
	}
	seek := func(fraction float64, duration int64) {
		if duration > 0 && !v.busy.Get() && v.player.Get().SongID == id {
			ms := seekPosition(fraction, duration)
			v.send(command{path: "/player/seek", body: map[string]any{"songId": id, "positionMs": ms}})
		}
	}
	ui.Effect(func() {
		if !dragging.Get() && !v.busy.Get() {
			syncPlayer()
		}
	})
	// 键盘和辅助功能会直接改变滑块值，因此也走寻址；轮询回填的值不发送。
	ui.Watch(value.Get, func(value, _ float64) {
		if !dragging.Get() && value != synced {
			seek(value, v.player.Get().DurationMs)
		}
	})
	ui.SliderBase(value, 0.0, 1.0).Label("播放进度").DragAxis(s.Horizontal).
		Disabled(func() bool { return v.busy.Get() || v.player.Get().DurationMs <= 0 }).
		Style(s.Width(s.Fill), s.Height(spanHeight), s.Justify(s.Center)).OnPointer(func(event ui.PointerEvent) {
		if event.Button != 0 {
			return
		}
		switch event.Kind {
		case ui.PointerPress:
			dragDuration = v.player.Get().DurationMs
			dragging.Set(true)
		case ui.PointerRelease:
			if dragging.Get() {
				seek(value.Get(), dragDuration)
				dragging.Set(false)
			}
		case ui.PointerCancel:
			syncPlayer()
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
		ui.Text(func() string {
			if dragging.Get() {
				return playerClock(seekPosition(value.Get(), dragDuration))
			}
			if duration := v.player.Get().DurationMs; duration > 0 {
				return playerClock(seekPosition(value.Get(), duration))
			}
			return playerClock(position())
		})
		ui.DynamicOn(v.playbackLoading, func(loading bool) {
			if loading {
				ui.Text("正在加载歌曲").Style(s.TextColor(s.Palette.TextMuted))
			}
		})
		ui.Text(func() string {
			if duration := v.player.Get().DurationMs; duration > 0 {
				return playerClock(duration)
			}
			return "--:--"
		})
	})
}

var songSheetMotion = ui.Animate(&ui.Transition{Pose: true, Opacity: true, Animation: playerMotion})

func (v *screen) queueSheet(open *ui.Signal[bool]) {
	safe := ui.Current().SafeArea()
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.End), s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Label("播放队列").Style(s.Direction(s.Vertical), s.Width(s.Fill), s.MaxWidth(560), s.Height(s.Percent(75)),
			s.Background(s.Palette.Surface), s.Radius(24, 24, 0, 0), s.Padding(12), s.Gap(8),
			s.PaddingBottom(func() float32 { return 12 + safe.Get().Bottom }),
			songSheetMotion, s.Enter(s.Y(32), s.Opacity(0)), s.Exit(s.Y(32), s.Opacity(0))).Children(func() {
			ids := ui.NewMemoFunc(func() []string { return v.player.Get().Queue }, slices.Equal)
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
					message = v.player.Get().PlaybackError
				}
				if message != "" {
					ui.Text(message).Style(s.Width(s.Fill), s.MaxLines(2))
				}
			})
			tracks := ui.NewMemoFunc(func() map[string]song {
				data := v.songs.Get()
				if data == nil {
					return nil
				}
				byID := make(map[string]song, len(data.Songs))
				for _, track := range data.Songs {
					byID[track.ID] = track
				}
				return byID
			}, nil)
			onlineTracks := ui.NewSignalFunc(map[string]song(nil), nil)
			type queueTracksResult struct {
				tracks map[string]song
				ok     bool
			}
			online := ui.NewAsyncFunc(func() []string {
				var onlineIDs []string
				for _, id := range ids.Get() {
					if strings.HasPrefix(id, "online:") {
						onlineIDs = append(onlineIDs, id)
					}
				}
				return onlineIDs
			}, func(ctx context.Context, onlineIDs []string) (queueTracksResult, error) {
				if len(onlineIDs) == 0 {
					return queueTracksResult{ok: true}, nil
				}
				request, cancel := context.WithTimeout(ctx, 12*time.Second)
				defer cancel()
				var data library
				if err := call(request, "/library/queue-tracks", map[string][]string{"songIds": onlineIDs}, &data); err != nil {
					return queueTracksResult{}, nil
				}
				byID := make(map[string]song, len(data.Songs))
				for _, track := range data.Songs {
					byID[track.ID] = track
				}
				return queueTracksResult{tracks: byID, ok: true}, nil
			}, slices.Equal)
			ui.WatchFunc(online.Get, func(result, _ queueTracksResult) {
				if result.ok {
					onlineTracks.Set(result.tracks)
				}
			}, nil)
			ui.DynamicOn(func() bool { return len(ids.Get()) == 0 }, func(empty bool) {
				if empty {
					ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Text("空空如也~").Style(s.TextColor(s.Palette.TextMuted))
					})
					return
				}
				indices := ui.NewMemoFunc(func() []int {
					items := make([]int, len(ids.Get()))
					for i := range items {
						items[i] = i
					}
					return items
				}, slices.Equal)
				ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Height(0)).Children(func() {
					list := ui.List(indices, func(i int) int { return i }, func(i int, _ ui.ListRow) {
						ui.DynamicOn(func() song {
							queue := ids.Get()
							if i >= len(queue) {
								return song{}
							}
							id := queue[i]
							if track, ok := tracks.Get()[id]; ok {
								return track
							}
							if track, ok := onlineTracks.Get()[id]; ok {
								return track
							}
							state := v.player.Get()
							if state.SongID == id && state.Song != nil {
								return *state.Song
							}
							if track, ok := v.queueAdded[id]; ok {
								return track
							}
							return song{ID: id, Title: "未知曲目"}
						}, func(track song) {
							if track.ID != "" {
								target := map[string]any{"songId": track.ID, "index": i}
								ui.Row().Style(s.Width(s.Fill), s.Height(64), s.Align(s.Center), s.Gap(4)).Children(func() {
									ui.Box().Style(s.Grow(1), s.Width(0)).Children(func() {
										action := command{path: "/player/queue-play", body: target}
										artist, album := track.Artist, track.Album
										if strings.TrimSpace(artist) == "" {
											artist = "未知艺术家"
										}
										if strings.TrimSpace(album) == "" {
											album = "未知专辑"
										}
										v.songRowWithSubtitle(track, artist+" - "+album, action, func() bool { return currentIndex.Get() == i })
									})
									mediaButton(func() string { return "从队列移除 " + track.label() }, func() *ui.SVG { return titleCloseIcon }, 36, 18,
										v.busy.Get, func() {
											v.send(command{path: "/player/queue-remove", body: target})
										})
								})
							}
						})
					}).RowHeight(songRowHeight).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 0, 16))
					scroll := ui.NewScrollState()
					list.TrackScroll(scroll)
					currentSongJump(list, scroll, currentIndex.Get, nil)
				})
			})
		})
	})
}
