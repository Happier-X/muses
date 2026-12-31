package main

import (
	"context"
	"math"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var artworkRequests = make(chan struct{}, 4)

type trackArtwork struct {
	id      string
	bitmap  *ui.Bitmap
	flow    *flowCover
	tint    s.Color
	lights  [4]s.Color
	pending bool
}

// 调用方在可见路由或条目变化时重建作用域，取消旧请求。
func loadPart[T any](id string, fetch func(context.Context, string) (T, error), show func(T)) {
	ui.Errored(func(err error, retry func()) { ui.Button("重试").OnClick(retry) }, func() {
		ui.Loading(func() { ui.Text("加载中…") }, func() {
			result := ui.NewAsync(func() string { return id }, func(ctx context.Context, id string) (T, error) {
				ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
				defer cancel()
				return fetch(ctx, id)
			})
			ui.Dynamic(func() { show(result.Get()) })
		})
	})
}

// 每首歌的播放页只保留最近一次成功加载的歌词。翻回封面仍会取消未完成的请求。
func playerLyricPage(id string, fetch func(context.Context, string) ([]lyricLine, error)) func(int64, func([]lyricLine)) {
	var cached []lyricLine
	var revision int64
	return func(epoch int64, show func([]lyricLine)) {
		if revision != epoch {
			cached = nil
			revision = epoch
		}
		if len(cached) > 0 {
			show(cached)
			return
		}
		loadPart(id, fetch, func(lines []lyricLine) {
			if len(lines) > 0 {
				cached = lines
			}
			show(lines)
		})
	}
}

func (v *screen) detail(artwork func(string) trackArtwork, openQueue func(), player *playerOverlay) {
	ctx := ui.Current()
	playerTheme := ui.DarkTheme()
	playerTheme.Background = s.Hex("#05070d")
	playerTheme.Surface = s.Hex("#1a1e2e")
	playerTheme.SurfaceHover = s.RGBA(255, 255, 255, 0.12)
	playerTheme.SurfacePressed = s.RGBA(255, 255, 255, 0.18)
	displayed := ui.NewSignal(trackArtwork{})
	ui.Watch(func() trackArtwork { return artwork(v.playerStatus().SongID) }, func(cover, _ trackArtwork) {
		if !cover.pending {
			displayed.Set(cover)
		}
	})
	contentColor := func() s.Color {
		if v.preferences.Get().CoverContentColor && !ctx.Preferences().HighContrast {
			if tint := displayed.Get().tint; tint.IsSet() {
				return tint
			}
		}
		return s.RGB(255, 255, 255)
	}
	ui.Themed(func() *ui.Theme {
		tint := contentColor()
		theme := *playerTheme
		theme.Text = tint.Alpha(.95)
		theme.TextMuted = tint.Alpha(.60)
		return &theme
	}).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Transparent)).Children(func() {
		playerBackdrop(displayed.Get, player.backgroundAlpha)
		// 流光延伸至系统栏下方，只有交互内容避开刘海、手势条和键盘。
		safe := ctx.SafeArea()
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Dynamic(func() s.Attr {
			in := safe.Get()
			return s.Padding(in.Top+player.titleHeight, in.Right, in.Bottom, in.Left)
		})).Children(func() {
			v.detailContent(artwork, contentColor, openQueue, player)
		})
	})
}

func (v *screen) detailContent(artwork func(string) trackArtwork,
	contentColor func() s.Color, openQueue func(), player *playerOverlay,
) {
	lyrics := ui.NewSignal(false)
	window := ui.Current().Size()
	wide := ui.NewMemo(func() bool {
		size := window.Get()
		return widePlayerLayout(size.Width, size.Height)
	})
	page := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Dynamic(func() s.Attr {
		if wide.Get() {
			return s.Of(s.Padding(8, 24, 16, 24), s.Gap(8))
		}
		return s.Padding(16, 0, 16, 0)
	}))
	var dismissRegion lyricDismissRegion
	dismissPointer := attachPlayerDismiss(page, &dismissRegion, func() bool { return wide.Get() || lyrics.Get() }, player)
	page.Children(func() {
		ui.DynamicOn(func() string { return v.playerStatus().SongID }, func(id string) {
			if id == "" {
				ui.Text("未选曲")
				return
			}
			cover := func() *ui.Bitmap { return artwork(id).bitmap }
			position := v.lyricPosition(id)
			var coverBottom func() float32
			showHeading := func(padding float32) {
				ui.Row().Style(s.Width(s.Fill), s.Padding(0, padding), s.Align(s.Center), s.Gap(8), s.Y(player.collapseOffsetY), ui.LiveOpacity(player.headingAlpha)).Children(func() {
					ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(2)).Children(func() {
						ui.DynamicOn(func() string { return v.currentTrack().Title }, func(title string) {
							repeatingText(title, 20, 26, func() s.Color { return contentColor().Alpha(.95) },
								func() bool { return true }, s.Width(s.Fill), s.Of(s.FontWeight(s.Semibold), s.LetterSpacing(.2)))
						})
						ui.DynamicOn(func() string { return strings.TrimSpace(v.currentTrack().Artist) }, func(artist string) {
							if artist != "" {
								repeatingText(artist, 13, 18, func() s.Color { return contentColor().Alpha(.60) },
									func() bool { return true }, s.Width(s.Fill), s.Attr{})
							}
						})
					})
					v.playerFavoriteButton(id, contentColor)
				})
			}
			showCover := func() {
				stage := ui.Box().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Align(s.Center), s.Justify(s.Center))
				size := stage.Size()
				side := func() float32 {
					bounds := size.Get()
					screen := window.Get()
					limit := float32(420)
					if screen.Height > 0 {
						limit = min(limit, screen.Height/2)
						if screen.Height <= 520 {
							limit = min(limit, 150, screen.Width*.34)
						}
					}
					if bounds.Width == 0 || bounds.Height == 0 {
						return min(160, limit)
					}
					return min(limit, bounds.Width, bounds.Height)
				}
				stage.Children(func() {
					tile := artworkTile(cover, "无封面", 12, ui.Cover, s.Width(side), s.Height(side),
						ui.LivePose(func() s.Transform { return player.artworkPose(stage, side()) }))
					coverBottom = func() float32 {
						bounds := tile.Bounds()
						return bounds.Y + bounds.H
					}
				})
			}
			lyricPage := playerLyricPage(id, loadLyrics)
			showLyrics := func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Y(player.collapseOffsetY), ui.LiveOpacity(player.contentAlpha)).Children(func() {
					ui.DynamicOn(func() int64 { return v.playerStatus().TagsRevision }, func(epoch int64) {
						lyricPage(epoch, func(lines []lyricLine) {
							lyricsView(lines, position, func() bool { return v.playerStatus().IsPlaying }, v.preferences.Get, contentColor, &dismissRegion, func(ms int64) {
								player := v.player.Peek()
								if player.SongID != id || v.busy.Peek() {
									return
								}
								if player.DurationMs > 0 {
									ms = min(ms, player.DurationMs)
								}
								v.send(command{path: "/player/seek", body: map[string]any{"songId": id, "positionMs": ms}})
							})
						})
					})
				})
			}
			ui.DynamicOn(wide.Get, func(sideBySide bool) {
				controls := func() {
					layer := ui.Box().Style(s.Width(s.Fill), ui.LiveOpacity(player.contentAlpha))
					if !sideBySide && coverBottom != nil {
						bindPlayerControlsReveal(layer, player, coverBottom)
					}
					layer.Children(func() {
						v.playerControls(id, position, openQueue, sideBySide)
					})
				}
				if sideBySide {
					ui.Row().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Gap(24)).Children(func() {
						panel := s.Of(s.Width(0), s.Grow(1), s.Height(s.Fill))
						ui.Column().Style(panel, s.Gap(8)).Children(func() {
							showHeading(0)
							showCover()
						})
						ui.Column().Style(panel, s.Align(s.Center), s.Justify(s.Center)).Children(showLyrics)
					})
					controls()
					return
				}
				// 翻页按完整屏宽移动，左右留白放在各页内，避免封面侧露出歌词。
				showHeading(24)
				playerPager(lyrics, func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Dynamic(func() s.Attr {
						h := window.Get().Height
						top := float32(32)
						if h <= 520 {
							top = 8
						}
						return s.Of(s.Padding(top, 24, 0, 24), s.Gap(playerPanelGap(h)))
					})).Children(func() {
						showCover()
						controls()
					})
				}, func() {
					ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 24), s.Overflow(s.Clip)).Children(showLyrics)
				}, dismissPointer)
			})
		})
		type playbackFailure struct{ songID, message string }
		ui.DynamicOn(func() playbackFailure {
			current := v.playerStatus()
			return playbackFailure{current.SongID, current.PlaybackError}
		}, func(failure playbackFailure) {
			if failure.message == "" {
				return
			}
			act := func(action string) {
				current := v.player.Peek()
				if current.SongID == failure.songID && current.PlaybackError == failure.message {
					v.send(command{path: "/player/" + action, body: map[string]string{"songId": failure.songID}})
				}
			}
			ui.Row().Style(s.Position(s.Absolute), s.Left(16), s.Right(16), s.Bottom(16), s.Align(s.Center),
				s.Padding(8, 12), s.Gap(8), s.Radius(8), s.Background(s.RGBA(26, 26, 26, .94)),
				s.TextColor(s.RGB(255, 255, 255))).Children(func() {
				ui.Text(failure.message).Style(s.Width(0), s.Grow(1))
				ui.Button("重试").Style(flatControl()).Disabled(v.busy.Get).OnClick(func() { act("retry") })
				ui.Button("×").Label("关闭播放错误").Style(flatControl()).Disabled(v.busy.Get).
					OnClick(func() { act("clear-error") })
			})
		})
	})
}

func widePlayerLayout(width, height float32) bool {
	return width >= 768 && height > 0 && height < width
}

// 按当前窗口管理时钟，主窗口隐藏不影响独立的桌面歌词窗口。
func (v *screen) lyricPosition(id string) func() int64 {
	position := ui.NewSignal[int64](0)
	ui.Watch(ui.Current().WindowHidden().Get, func(hidden, _ bool) {
		if !hidden {
			v.bindLyricClock(id, position)
		}
	})
	return position.Get
}

// 用相邻播放状态之间的单调时间推进音节，暂停、换歌或失联时停止。
func (v *screen) bindLyricClock(id string, position *ui.Signal[int64]) {
	view := ui.Current()
	loop := ui.OnFrame(func(frame ui.Frame) bool {
		state := v.player.Peek()
		if state.SongID != id || !state.IsPlaying || state.SampledAt.IsZero() {
			return false
		}
		ms := state.positionAt(frame.Now)
		position.Set(ms)
		return frame.Now.Sub(state.SampledAt) < 1500*time.Millisecond && (state.DurationMs <= 0 || ms < state.DurationMs)
	})
	ui.WatchFunc(v.player.Get, func(state, _ state) {
		if state.SongID != id {
			loop.Stop()
			return
		}
		position.Set(state.positionAt(view.Now()))
		if state.IsPlaying && !state.SampledAt.IsZero() {
			loop.Start()
		} else {
			loop.Stop()
		}
	}, nil)
}

func (v *screen) currentTrack() song {
	if v.trackView != nil {
		return v.trackView()
	}
	return v.resolveTrack(v.currentTrackSource())
}

type trackSource struct {
	libraryID string
	track     song
}

func (v *screen) currentTrackSource() trackSource {
	p := v.player.Get()
	if p.Song != nil {
		return trackSource{track: *p.Song}
	}
	if p.SongID == "" {
		return trackSource{}
	}
	fallback, ok := v.queueAdded[p.SongID]
	if !ok {
		fallback = song{ID: p.SongID, Title: "未知曲目"}
	}
	return trackSource{libraryID: p.SongID, track: fallback}
}

func (v *screen) resolveTrack(source trackSource) song {
	if source.libraryID != "" && v.songs != nil {
		if data := v.songs.Get(); data != nil {
			if index := slices.IndexFunc(data.Songs, func(track song) bool { return track.ID == source.libraryID }); index >= 0 {
				return data.Songs[index]
			}
		}
	}
	return source.track
}

func (v *screen) miniPlayer(artwork func(string) trackArtwork, openQueue func(), player *playerOverlay) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, 18, 8), coverMotion, s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0))).Children(func() {
		v.miniPlayerBar(artwork, openQueue, miniNormal, player, false)
	})
}

func miniPlayerCoverSize(compact bool) float32 {
	if compact {
		return 38
	}
	return 40
}

type miniLayout int

const (
	miniNormal miniLayout = iota
	miniCompact
	miniDesktop
)

func (v *screen) miniPlayerBar(artwork func(string) trackArtwork, openQueue func(), layout miniLayout, player *playerOverlay, transition bool) {
	compact := layout == miniCompact
	coverSize := miniPlayerCoverSize(compact)
	var lyric func() miniLyricSubtitle
	if player != nil {
		lyric = player.miniLyric
	}
	noTrack := func() bool { return v.playerStatus().SongID == "" }
	bar := ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Align(s.Center), s.Padding(0, 12), s.Gap(10), s.Radius(28))
	if layout == miniDesktop {
		bar.Style(s.Radius(0), s.Height(72), s.Shrink(0), s.Background(s.Palette.Surface))
	} else if !transition {
		bar.Style(s.Background(s.Palette.Surface), dockShadow)
	}
	if !transition {
		hidden := func() bool { return player != nil && player.mounted.Get() }
		bar.IgnoreInput(hidden).Style(s.Opacity(func() float32 {
			if hidden() {
				return 0
			}
			return 1
		}))
	}
	bar.Children(func() {
		currentSong := func() string { return v.playerStatus().SongID }
		openPlayer := func() {
			if player != nil && !transition {
				player.open(bar.Bounds(), layout)
			}
		}
		if transition {
			ui.Box().Style(s.Size(coverSize), s.Shrink(0))
		} else {
			ui.Button("").Label("打开播放详情的封面").Disabled(noTrack).OnClick(openPlayer).
				Style(flatControl(), s.Size(coverSize), s.Shrink(0), s.Padding(0), s.Radius(12)).Children(func() {
				ui.DynamicOn(currentSong, func(id string) {
					artworkTile(func() *ui.Bitmap { return artwork(id).bitmap }, "♪", 12, ui.Cover, s.Size(coverSize))
				})
			})
		}
		showInfo := func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
				ui.DynamicOn(func() string {
					if title := v.currentTrack().Title; title != "" {
						return title
					}
					return "空空如也~"
				}, func(title string) {
					repeatingText(title, 15, 18.75, func() s.Color { return s.Palette.Text },
						func() bool { return !noTrack() }, s.Width(s.Fill), s.FontWeight(s.Semibold))
				})
				v.miniPlayerSubtitle(compact, transition, lyric)
			})
		}
		if compact {
			ui.Button("").Label("播放详情").Disabled(noTrack).OnClick(openPlayer).
				Style(flatControl(), s.Width(0), s.Grow(1), s.Height(48), s.Padding(0), s.Radius(8)).Children(showInfo)
		} else {
			miniPlayerSwipe(currentSong, openPlayer, func(direction string) { v.send(control(direction)) }, showInfo)
		}
		if layout == miniDesktop {
			ui.Column().Style(s.Width(0), s.Grow(2), s.Padding(0, 18)).Children(func() {
				ui.DynamicOn(currentSong, func(id string) {
					v.seekBar(id, func() int64 { return v.player.Get().PositionMs })
				})
			})
		}
		ui.Row().Style(s.Align(s.Center), s.Gap(2), s.Shrink(0)).Children(func() {
			disabled := func() bool { return noTrack() || v.busy.Get() }
			if layout == miniDesktop {
				mediaButton(func() string { return "上一首" }, func() *ui.SVG { return previousIcon }, 40, 18, disabled, func() { v.send(control("previous")) })
			}
			ui.DynamicOn(v.playbackLoading, func(loading bool) {
				if loading {
					ui.Box().Style(s.Size(40), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Spinner().Label("正在加载歌曲").Style(s.Size(18), s.TextColor(s.Palette.Text))
					})
					return
				}
				mediaButton(v.playPauseLabel, v.playPauseIcon, 40, 18, func() bool { return noTrack() || v.busy.Get() }, func() { v.send(control("toggle")) })
			})
			if layout == miniDesktop {
				mediaButton(func() string { return "下一首" }, func() *ui.SVG { return nextIcon }, 40, 18, disabled, func() { v.send(control("next")) })
			}
			if !compact && openQueue != nil {
				queueButton(18, openQueue)
			}
		})
	})
}

func (v *screen) miniPlayerSubtitle(compact, transition bool, lyric func() miniLyricSubtitle) {
	const size, height = 13, 16.9
	textColor := func() s.Color { return s.Palette.TextMuted }
	window := ui.Current().Size()
	fallback := func() {
		ui.DynamicOn(func() string {
			track := v.currentTrack()
			artist := strings.TrimSpace(track.Artist)
			if artist == "" {
				artist = "未知艺术家"
			}
			if !compact && !transition && window.Get().Width >= 768 {
				album := strings.TrimSpace(track.Album)
				if album == "" {
					album = "未知专辑"
				}
				return artist + " - " + album
			}
			return artist
		}, func(subtitle string) {
			repeatingText(subtitle, size, height, textColor, func() bool { return true }, s.Width(s.Fill), s.Attr{})
		})
	}
	if lyric == nil || (compact && !transition) {
		fallback()
		return
	}
	ui.DynamicOn(func() string { return lyric().text }, func(text string) {
		if text == "" {
			fallback()
			return
		}
		timedLyricText(text, size, height, textColor, func() float32 { return lyric().progress })
	})
}

type miniLyricSubtitle struct {
	text     string
	progress float32
}

// 壳层保留歌词和滚动进度，展开态与转场中的迷你条共用同一来源。
func (v *screen) observeMiniLyrics(load func(context.Context, string) ([]lyricLine, error)) func() miniLyricSubtitle {
	subtitle := ui.NewSignal(miniLyricSubtitle{})
	hidden := ui.Current().WindowHidden()
	type lyricRequest struct {
		id       string
		revision int64
	}
	request := ui.NewMemo(func() lyricRequest {
		player := v.playerStatus()
		if v.preferences.Get().MiniLyrics {
			return lyricRequest{player.SongID, player.TagsRevision}
		}
		return lyricRequest{}
	})
	ui.Watch(request.Get, func(key, _ lyricRequest) {
		subtitle.Set(miniLyricSubtitle{})
		if key.id == "" {
			return
		}
		result := ui.NewAsync(func() string { return key.id }, func(ctx context.Context, id string) ([]lyricLine, error) {
			ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			lines, _ := load(ctx, id)
			return lines, nil
		})
		ui.WatchFunc(result.Get, func(lines, _ []lyricLine) {
			if len(lines) == 0 || lines[0].MS < 0 {
				return
			}
			// 隐藏时释放帧循环，恢复时沿用歌词并从当前播放位置重新定位。
			ui.Watch(hidden.Get, func(paused, _ bool) {
				if !paused {
					position := ui.NewSignal[int64](0)
					v.bindLyricClock(key.id, position)
					watchMiniLyricLine(lines, position.Get, subtitle)
				}
			})
		}, nil)
	})
	return subtitle.Get
}

func watchMiniLyricLine(lines []lyricLine, position func() int64, subtitle *ui.Signal[miniLyricSubtitle]) {
	ui.Watch(func() int { return lyricLineAtStart(lines, position()) }, func(index, _ int) {
		if index < 0 || strings.TrimSpace(lines[index].Text) == "" {
			subtitle.Set(miniLyricSubtitle{})
			return
		}
		line := lines[index]
		duration := line.DurationMS
		if index+1 < len(lines) {
			duration = lines[index+1].MS - line.MS
		}
		if duration <= 0 {
			duration = 5000
		}
		ui.Watch(func() float32 {
			return timedLyricProgress(position()-line.MS, duration)
		}, func(progress, _ float32) {
			subtitle.Set(miniLyricSubtitle{line.Text, progress})
		})
	})
}

func (v *screen) playingArtwork() func(string) trackArtwork {
	suspended := ui.NewSignal(false)
	if runtime.GOOS == "android" {
		// 安卓 onStop 后通知和悬浮歌词独立工作，保留它们共用的压缩缩略图。
		ui.OnCleanup(mygo.Power.OnSuspend(func() {
			suspended.Set(true)
			artworkMemoryCache.clear()
		}))
		ui.OnCleanup(mygo.Power.OnResume(func() { suspended.Set(false) }))
	}
	return v.observePlayingArtwork(artworkMemoryCache, loadArtwork, suspended.Get)
}

func (v *screen) observePlayingArtwork(cache *artworkCache, load func(context.Context, string, bool) (trackArtwork, error), suspended func() bool) func(string) trackArtwork {
	result := ui.NewSignal(trackArtwork{})
	type artworkKey struct {
		id       string
		revision int64
	}
	ui.Watch(func() artworkKey {
		if suspended() {
			return artworkKey{}
		}
		p := v.playerStatus()
		return artworkKey{p.SongID, p.TagsRevision}
	}, func(key, prev artworkKey) {
		id := key.id
		if id == "" {
			result.Set(trackArtwork{})
			return
		}
		if id == prev.id && key.revision != prev.revision {
			cache.invalidate(id)
		}
		// 切回已取色的曲目时直接显示封面，避免先闪一帧占位图。
		if cover, ok := cache.lookup(id, true); ok {
			result.Set(cover)
			return
		}
		result.Set(trackArtwork{id: id, pending: true})
		request := ui.NewAsync(func() string { return id }, func(ctx context.Context, id string) (trackArtwork, error) {
			cover, _ := cache.load(ctx, id, true, load)
			return cover, nil
		})
		ui.Watch(request.Get, func(cover, _ trackArtwork) {
			if cover.id == id {
				result.Set(cover)
			}
		})
	})
	return func(id string) trackArtwork {
		// 等待中的封面会让播放页延用旧背景，后台则应直接卸下旧图。
		if suspended() {
			return trackArtwork{}
		}
		cover := result.Get()
		if cover.id == id {
			return cover
		}
		return trackArtwork{id: id, pending: id != ""}
	}
}

func fetchArtwork(ctx context.Context, id string, sampleColor bool) (trackArtwork, error) {
	cover := trackArtwork{id: id}
	if id == "" {
		return cover, nil
	}
	return artworkMemoryCache.load(ctx, id, sampleColor, loadArtwork)
}

func loadArtwork(ctx context.Context, id string, sampleColor bool) (trackArtwork, error) {
	cover := trackArtwork{id: id}
	select {
	case artworkRequests <- struct{}{}:
		defer func() { <-artworkRequests }()
	case <-ctx.Done():
		return cover, ctx.Err()
	}
	data, err := loadCover(ctx, id)
	if err != nil || len(data) == 0 {
		return cover, nil
	}
	return decodeArtwork(ctx, id, data, sampleColor)
}

func decodeArtwork(ctx context.Context, id string, data []byte, sampleColor bool) (trackArtwork, error) {
	cover := trackArtwork{id: id}
	if err := ctx.Err(); err != nil {
		return cover, err
	}
	if sampleColor {
		bitmap, pixels := decodePlaybackCover(ctx, data)
		cover.bitmap = bitmap
		if pixels != nil {
			palette := sampleCoverColor(pixels)
			cover.tint, cover.lights = palette.tint, palette.lights
			cover.flow = preprocessFlowCover(pixels)
		}
	} else {
		cover.bitmap, _ = ui.DecodeBitmapScaled(data, artworkSide)
	}
	return cover, ctx.Err()
}

func coverTile(id string, size, radius float32, placeholder string) {
	collectionArtwork(id, placeholder, radius, s.Size(size))
}

func collectionArtwork[R s.CornersValue](id string, placeholder string, radius R, size s.Attr) {
	if id == "" {
		artworkFrame(radius, size).Children(func() { ui.Text(placeholder).Style(s.TextColor(s.Palette.TextMuted)) })
		return
	}
	// 列表行重回视口时，已解码的封面无需再启动异步任务和入场动画。
	if cover, ok := artworkMemoryCache.lookup(id, false); ok {
		artworkFrame(radius, size).Children(func() {
			ui.Image(cover.bitmap).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(radius))
		})
		return
	}
	cover := exploreArtwork(func() string { return id })
	artworkTile(cover.Get, placeholder, radius, ui.Cover, size)
}

func artworkFrame[R s.CornersValue](radius R, size ...s.Attr) ui.Element {
	return ui.Box().Style(s.Of(size...), s.Radius(radius), s.Background(s.Palette.Background), s.Align(s.Center), s.Justify(s.Center))
}

func artworkTile[R s.CornersValue](bitmap func() *ui.Bitmap, placeholder string, radius R, fit ui.Fit, size ...s.Attr) ui.Element {
	return artworkFrame(radius, size...).Children(func() {
		fallback := func() { ui.Text(placeholder).Style(s.TextColor(s.Palette.TextMuted)) }
		ui.Loading(fallback, func() {
			ui.Dynamic(func() {
				if image := bitmap(); image != nil {
					ui.Image(image).Fit(fit).Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(radius), coverMotion, s.Enter(s.Opacity(0)))
				} else {
					fallback()
				}
			})
		})
	})
}

// 桌面长列表中，新进入视口的行会追上仍在延迟移动的行。桌面只使用列表自身的滚动动画。
const staggerLyrics = runtime.GOOS != "windows"

func lyricLineClock(points []int64, position func() int64) func() int64 {
	return ui.NewMemo(func() int64 { return lyricIntervalStart(points, position()) }).Get
}

func lyricsView(lines []lyricLine, position func() int64, playing func() bool, preferences func() playbackSettings,
	contentColor func() s.Color, dismissRegion *lyricDismissRegion, seek func(int64),
) {
	if len(lines) == 0 {
		ui.Text("暂无歌词").Style(s.TextColor(s.Palette.TextMuted))
		return
	}
	timed := lines[0].MS >= 0
	// 纯文本歌词只供浏览，无需建立时间索引或订阅逐帧播放位置。
	lineTime := func() int64 { return math.MinInt64 }
	var lineEnds, maxEnds []int64
	var gaps []lyricInterlude
	if timed {
		lineEnds, maxEnds = lyricLineEnds(lines)
		gaps = sourceLyricInterludes(lines)
		lineTime = lyricLineClock(lyricBoundaries(lines, lineEnds, gaps), position)
	}

	current := ui.NewMemo(func() int { return activeLine(lines, lineTime()) })
	firstActive := ui.NewMemo(func() int { return firstActiveLyricLine(lines, maxEnds, lineTime()) })
	activeGap := ui.NewMemo(func() int {
		if len(gaps) == 0 {
			return -1
		}
		return activeLyricInterlude(gaps, lineTime())
	})
	focusLine := ui.NewMemo(func() int {
		if gap := activeGap.Get(); gap >= 0 {
			return gaps[gap].nextLine
		}
		if index := firstActive.Get(); index >= 0 {
			return index
		}
		return max(0, current.Get())
	})
	type lyricRow struct {
		line int
		gap  int
	}
	rows := make([]lyricRow, 0, len(lines)+len(gaps)+2)
	lineRows := make([]int, len(lines))
	gapRows := make([]int, len(gaps))
	if timed {
		rows = append(rows, lyricRow{line: -1, gap: -1})
	}
	gapIndex := 0
	for index := range lines {
		if gapIndex < len(gaps) && gaps[gapIndex].nextLine == index {
			gapRows[gapIndex] = len(rows)
			rows = append(rows, lyricRow{line: index, gap: gapIndex})
			gapIndex++
		}
		lineRows[index] = len(rows)
		rows = append(rows, lyricRow{line: index, gap: -1})
	}
	if timed {
		rows = append(rows, lyricRow{line: len(lines), gap: -1})
	}
	browsing := ui.NewSignal(false)
	ctx := ui.Current()
	viewport := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
	viewportSize := viewport.Size()
	rowElements := make(map[int]lyricFollowRow)
	scroll := ui.NewScrollState()
	lineControl := flatControl()
	if runtime.GOOS == "windows" {
		// 滚动经过静止的鼠标时不逐行点亮背景，仅保留按下反馈。
		lineControl = s.Of(lineControl, s.Hover(s.Background(s.Transparent)))
	}
	if dismissRegion != nil {
		*dismissRegion = lyricDismissRegion{viewport, scroll}
		ui.OnCleanup(func() {
			if dismissRegion.scroll == scroll {
				*dismissRegion = lyricDismissRegion{}
			}
		})
	}
	viewport.Children(func() {
		list := ui.List(rows, func(item lyricRow) lyricRow { return item }, func(item lyricRow, row ui.ListRow) {
			i := item.line
			if i == -1 || i == len(lines) {
				fraction := lyricFocusFraction
				if i == len(lines) {
					fraction = 1 - lyricFocusFraction
				}
				ui.Box().Style(s.Width(s.Fill), s.Height(func() float32 {
					return viewportSize.Get().Height * fraction
				}))
				return
			}
			rowIndex := lineRows[i]
			if item.gap >= 0 {
				rowIndex = gapRows[item.gap]
			}
			followRow := lyricFollowRow{element: row.Element()}
			var travelStyle s.Attr
			if staggerLyrics && timed && item.gap < 0 {
				followRow.travel = ui.NewAnimated(0, ui.Smooth)
				followRow.staggering = ui.NewSignal(false)
				travelStyle = s.Y(func() float32 {
					if !followRow.staggering.Get() || ctx.Preferences().ReduceMotion || browsing.Get() ||
						(followRow.travel.Settled() && !scroll.Scrolling()) {
						return 0
					}
					return scroll.Y() - followRow.travel.Get()
				})
			}
			rowElements[rowIndex] = followRow
			ui.OnCleanup(func() { delete(rowElements, rowIndex) })
			if item.gap >= 0 {
				lyricInterludeRow(gaps[item.gap], position, contentColor, func() bool { return activeGap.Get() == item.gap })
				return
			}
			line := lines[i]
			active := ui.NewMemo(func() bool {
				if !timed || activeGap.Get() >= 0 {
					return false
				}
				if firstActive.Get() < 0 {
					return current.Get() == i
				}
				ms := lineTime()
				return line.MS <= ms && ms < lineEnds[i]
			})
			var focusStyle s.Attr
			if timed {
				origin := float32(0)
				if line.Flipped {
					origin = 1
				}
				look := ui.NewMemo(func() lyricFocusLook {
					preferences := ctx.Preferences()
					if preferences.HighContrast || preferences.ReduceMotion || browsing.Get() || active.Get() {
						return lyricFocusLook{scale: 1}
					}
					focus := focusLine.Get()
					last := focus
					if activeGap.Get() < 0 {
						last = max(focus, current.Get())
					}
					return inactiveLyricFocus(i, focus, last, viewportSize.Get().Width, playing())
				})
				focusStyle = s.Of(s.Origin(origin, .5), lyricFocusMotion,
					s.Blur(func() float32 { return look.Get().blur }), s.Scale(func() float32 { return look.Get().scale }))
			}
			showLine := func() {
				showVoice := func(voice lyricLine) {
					if strings.TrimSpace(voice.Text) == "" {
						return
					}
					var end int64
					if timed {
						end = lyricVoiceEnd(voice, lineEnds[i])
					}
					voiceActive := ui.NewMemo(func() bool {
						if !timed || activeGap.Get() >= 0 {
							return false
						}
						ms := lineTime()
						return voice.MS <= ms && ms < end
					})
					padding := s.Padding(4, 0, 4, 14)
					if voice.Flipped {
						padding = s.Padding(4, 14, 4, 0)
					}
					ui.Column().Style(s.Width(s.Fill), padding).Children(func() {
						lyricVoiceText(voice, 18, position, preferences, func() s.Color {
							return contentColor().Alpha(.72)
						}, voiceActive.Get)
					})
				}
				for _, voice := range line.Accompaniment {
					if voice.MS < line.MS {
						showVoice(voice)
					}
				}
				lyricVoiceText(line, 24, position, preferences, contentColor, active.Get)
				for _, voice := range line.Accompaniment {
					if voice.MS >= line.MS {
						showVoice(voice)
					}
				}
			}
			ui.Column().Style(s.Width(s.Fill), travelStyle).Children(func() {
				if line.MS >= 0 && seek != nil {
					ui.Button("").Label(line.Text).Style(lineControl, s.Width(s.Fill), s.Padding(14, 0), s.Radius(8)).
						OnClick(func() { seek(line.MS) }).Children(func() {
						ui.Column().Style(s.Width(s.Fill), focusStyle).Children(showLine)
					})
				} else {
					ui.Column().Style(s.Width(s.Fill), s.Padding(14, 0), focusStyle).Children(showLine)
				}
			})
		}).EstimatedRowHeight(57).Style(s.Width(s.Fill), s.Height(s.Fill))
		list.TrackScroll(scroll).Scrollbars(false)
		if timed {
			followLyricFocus(list.ScrollTo, viewport, scroll, rowElements, func() lyricFollowTarget {
				if gap := activeGap.Get(); gap >= 0 {
					return lyricFollowTarget{row: gapRows[gap], line: gaps[gap].nextLine, gentle: true}
				}
				line := focusLine.Get()
				var interval int64
				if line > 0 {
					interval = lyricActivationMS(lines[line]) - lyricActivationMS(lines[line-1])
				}
				return lyricFollowTarget{row: lineRows[line], line: line, interval: interval}
			}, browsing)
		}
	})
}

func lyricVoiceText(line lyricLine, size float32, position func() int64, preferences func() playbackSettings,
	contentColor func() s.Color, active func() bool,
) {
	align := s.Start
	if line.Flipped {
		align = s.End
	}
	lineStyle := s.Of(s.Width(s.Fill), s.TextAlign(align), s.FontSize(size), s.LineHeight(1.2), s.FontWeight(s.Semibold))
	if slices.ContainsFunc(line.Syllables, func(word lyricWord) bool { return len(word.Ruby) > 0 }) {
		ctx := ui.Current()
		type rubyLayout struct {
			show bool
			font string
		}
		ui.DynamicOn(func() rubyLayout {
			if !preferences().Romanization {
				return rubyLayout{}
			}
			return rubyLayout{show: true, font: ctx.Theme().Font}
		}, func(layout rubyLayout) {
			if layout.show {
				rubyLyricText(line, size, layout.font, lineStyle, position, contentColor, active)
			} else {
				lyricText(line, size, align, lineStyle, true, position, contentColor, active)
			}
		})
	} else {
		lyricText(line, size, align, lineStyle, true, position, contentColor, active)
	}
	ui.Dynamic(func() {
		prefs := preferences()
		secondarySize := max(13, size*.65)
		style := s.Of(s.Width(s.Fill), s.TextAlign(align), s.FontSize(secondarySize), s.LineHeight(1.2))
		if prefs.Romanization {
			if romanized := romanizedLine(line); strings.TrimSpace(romanized.Text) != "" {
				if len(romanized.Syllables) > 0 {
					lyricText(romanized, secondarySize, align, style, false, position, contentColor, active)
				} else {
					ui.Text(romanized.Text).Style(style, s.TextColor(s.Palette.TextMuted))
				}
			}
		}
		if prefs.Translation && line.Translation != "" {
			ui.Text(line.Translation).Style(style, s.TextColor(s.Palette.TextMuted))
		}
	})
}

func rubyLyricText(line lyricLine, size float32, family string, style s.Attr, position func() int64,
	contentColor func() s.Color, active func() bool,
) {
	ctx := ui.Current()
	baseText := s.Of(s.FontSize(size), s.FontWeight(s.Semibold), s.LineHeight(1.2), s.SingleLine(true))
	rubyText := s.Of(s.FontSize(size/2), s.FontWeight(s.Semibold), s.LineHeight(1), s.SingleLine(true))
	tint := ui.NewMemo(contentColor)
	playing := ui.NewMemo(active)
	paintText := func(part lyricLine, style s.Attr, width, height float32, paint lyricFillPainter) {
		now := lyricPaintClock(part.Syllables, position, playing.Get)
		// 保留文字元素的原生基线和无障碍文本，以遮罩绘制字形。
		element := ui.Text(part.Text).Style(style, s.Width(s.Fill), s.TextAlign(s.Center), s.TextColor(s.Transparent)).
			Draw(func(p *ui.Painter, bounds ui.Rect) {
				bounds.X += (bounds.W - width) / 2
				bounds.Y += (bounds.H - height) / 2
				paint(p, bounds, tint.Peek(), playing.Peek(), now.Peek())
			})
		ui.Effect(func() {
			tint.Get()
			playing.Get()
			now.Get()
			ctx.Preferences()
			element.Repaint()
		})
	}
	ui.RichText(func() {
		visitLyricFragments(line, func(text string, word *lyricWord) {
			var annotation strings.Builder
			if word != nil {
				for _, ruby := range word.Ruby {
					annotation.WriteString(ruby.Text)
				}
			}
			if strings.TrimSpace(annotation.String()) == "" {
				progress := ui.NewMemo(func() float32 {
					if word == nil || !playing.Get() {
						return 0
					}
					return word.Progress(position())
				})
				ui.Text(text).Style(s.TextColor(func() s.Color {
					bright := ctx.Theme().Resolve(tint.Get())
					return bright.Alpha(.60).Mix(bright, progress.Get())
				}))
				return
			}
			font := s.Font(family)
			base := lyricLine{Text: text, Syllables: []lyricWord{*word}}
			ruby := lyricLine{Text: annotation.String(), Syllables: word.Ruby}
			baseWidth, baseHeight, paintBase := shapeLyricFill(base, s.Of(font, baseText), ui.TextShape{}, lyricFillOptions{motion: true})
			rubyWidth, rubyHeight, paintRuby := shapeLyricFill(ruby, s.Of(font, rubyText), ui.TextShape{}, lyricFillOptions{})
			// 主字保留在正常布局中，整组以主字的基线与旁边文字对齐。
			ui.Column().Style(s.Width(max(baseWidth, rubyWidth)), s.Padding(rubyHeight, 0, 0)).Children(func() {
				paintText(base, baseText, baseWidth, baseHeight, paintBase)
				paintText(ruby, s.Of(rubyText, s.Height(rubyHeight), s.Position(s.Absolute), s.Top(0), s.Left(0)),
					rubyWidth, rubyHeight, paintRuby)
			})
		})
	}).Style(style)
}

func lyricText(line lyricLine, size float32, align s.Alignment, style s.Attr, motion bool, position func() int64,
	contentColor func() s.Color, active func() bool,
) {
	if len(line.Syllables) == 0 {
		ui.Text(line.Text).Style(style, lyricMotion, s.TextColor(func() s.Color {
			tint := contentColor()
			if active() {
				return tint
			}
			return tint.Alpha(.60)
		}))
		return
	}
	timedLyricLine(line, size, align, style, motion, position, contentColor, active)
}

const lyricFocusFraction float32 = 0.35

var lyricFocusMotion = ui.Animate(&ui.Transition{Pose: true, Animation: playerMotion})

type lyricFocusLook struct {
	blur, scale float32
}

func inactiveLyricFocus(index, first, last int, width float32, playing bool) lyricFocusLook {
	distance := max(index-last, last-index)
	if index < first {
		distance = first - index + 1
	}
	blur := float32(1 + distance)
	if width <= 1024 {
		blur *= .8
	}
	scale := float32(1)
	if playing {
		scale = .97
	}
	return lyricFocusLook{blur: min(5, blur), scale: scale}
}

func lyricInterludeRow(gap lyricInterlude, position func() int64, color func() s.Color, active func() bool) {
	ui.Box().Style(s.Width(s.Fill), s.Height(56)).Children(func() {
		ui.DynamicOn(active, func(visible bool) {
			if !visible {
				return
			}
			now := ui.NewMemo(position)
			tint := ui.NewMemo(color)
			dots := ui.Box().Role(ui.RoleText).Label("间奏").Style(s.Width(s.Fill), s.Height(48)).
				Draw(func(p *ui.Painter, bounds ui.Rect) {
					remaining := gap.countdownEndMS - now.Peek()
					if bounds.Empty() || remaining <= 0 {
						return
					}
					elapsed := float64(max(0, now.Peek()-gap.startMS))
					segment := float64(gap.countdownEndMS-gap.startMS) / 3
					fade := min(1, float32(remaining)/375)
					breath := float32(1)
					if !p.Preferences().ReduceMotion {
						breath += .05 * float32(math.Sin(elapsed/1500*2*math.Pi))
					}
					for i := range 3 {
						progress := float32(min(1, max(.25, elapsed/segment-float64(i))))
						radius := 5 * breath
						if i == 2 {
							radius *= 1 + progress*.18
						}
						x, y := bounds.X+5+float32(i)*18, bounds.Y+bounds.H/2
						p.Fill(ui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius},
							tint.Peek().Alpha(progress*fade), radius)
					}
				})
			ui.Effect(func() {
				now.Get()
				tint.Get()
				dots.Repaint()
			})
		})
	})
}

type lyricFollowTarget struct {
	row, line int
	interval  int64
	gentle    bool
}

type lyricFollowRow struct {
	element    ui.Element
	travel     *ui.Animated
	staggering *ui.Signal[bool]
}

func (row lyricFollowRow) stopStagger() {
	if row.staggering != nil && row.staggering.Peek() {
		row.staggering.Set(false)
		row.travel.Stop()
	}
}

type visibleLyricRow struct {
	index  int
	bottom float32
}

func lyricRowDelays(rows []visibleLyricRow, focus int, topAfterScroll float32) []time.Duration {
	delays := make([]time.Duration, len(rows))
	step, delay := 50*time.Millisecond, time.Duration(0)
	for i, row := range rows {
		delays[i] = delay
		if row.bottom >= topAfterScroll {
			delay += step
			if row.index >= focus {
				step = step * 20 / 21
			}
		}
	}
	return delays
}

func staggerLyricRows(rows map[int]lyricFollowRow, frame ui.Rect, focus int, offset, destination float32, scrolling bool, animation ui.Animation) {
	var visible []visibleLyricRow
	for index, row := range rows {
		bounds := row.element.LayoutBounds()
		if row.travel == nil || bounds.Empty() || bounds.Y >= frame.Y+frame.H || bounds.Y+bounds.H <= frame.Y {
			row.stopStagger()
			continue
		}
		visible = append(visible, visibleLyricRow{index, bounds.Y + bounds.H})
	}
	slices.SortFunc(visible, func(a, b visibleLyricRow) int { return a.index - b.index })
	for i, delay := range lyricRowDelays(visible, focus, frame.Y+destination-offset) {
		row := rows[visible[i].index]
		if !row.staggering.Peek() || (row.travel.Settled() && !scrolling) {
			if delay == 0 {
				row.stopStagger()
				continue
			}
			row.travel.Jump(offset)
		}
		row.staggering.Set(true)
		animation.Delay = delay
		row.travel.Animate(destination, animation)
	}
}

func lyricFollowSpring(interval int64, gentle bool) ui.Animation {
	stiffness, damping := 90.0, 15.0
	if interval > 0 && !gentle {
		gap := float64(min(800, max(100, interval))-100) / 700
		stiffness = 170 + 50*math.Pow(1-gap, .2)
		damping = 2 * math.Sqrt(stiffness)
	}
	return ui.Animation{Spring: ui.SpringOptions{Stiffness: stiffness, Damping: damping, Precision: .01}}
}

func followLyricFocus(scrollToRow func(int, s.Alignment, ...ui.Animation), viewport ui.Element, scroll *ui.ScrollState,
	rowElements map[int]lyricFollowRow, current func() lyricFollowTarget, browsing *ui.Signal[bool],
) {
	view := ui.Current()
	size := viewport.Size()
	var target, previous lyricFollowTarget
	var attempts, corrections int
	var placed, estimateUsed, returning, reduced, gentle, stagger bool
	stopStagger := func() {
		if !staggerLyrics {
			return
		}
		for _, row := range rowElements {
			row.stopStagger()
		}
	}
	loop := ui.OnFrame(func(ui.Frame) bool {
		if browsing.Peek() {
			return false
		}
		frame := viewport.LayoutBounds()
		var row ui.Rect
		if focus, ok := rowElements[target.row]; ok {
			row = focus.element.LayoutBounds()
		}
		if row.Empty() {
			if !estimateUsed {
				stopStagger()
				scrollToRow(target.row, s.Center)
				estimateUsed = true
			}
			attempts++
			return attempts < 4
		}
		delta := row.Y + row.H/2 - frame.Y - lyricFocusFraction*frame.H
		distance := math.Abs(float64(delta))
		offset := scroll.Y()
		destination := offset + delta
		animate := placed && !estimateUsed && !reduced && distance < float64(frame.H)
		placed = true
		previous = target
		if distance < .5 {
			if reduced && scroll.Scrolling() {
				scroll.ScrollTo(0, destination)
			}
			return false
		}
		if animate && corrections == 0 {
			animation := lyricFollowSpring(target.interval, gentle)
			if stagger {
				destination = max(0, min(scroll.MaxY(), destination))
				staggerLyricRows(rowElements, frame, target.row, offset, destination, scroll.Scrolling(), animation)
			}
			scroll.ScrollTo(0, destination, animation)
		} else {
			stopStagger()
			scroll.ScrollTo(0, destination)
			corrections++
			// 未测量的行定位后可能因注音或换行而变高，使用实测高度再对一次焦点。
			return corrections < 3
		}
		return false
	})
	type followState struct {
		size              ui.Size
		target            lyricFollowTarget
		browsing, reduced bool
	}
	ui.Watch(func() followState {
		if browsing.Get() {
			return followState{browsing: true}
		}
		return followState{size: size.Get(), target: current(), reduced: view.Preferences().ReduceMotion}
	}, func(next, _ followState) {
		loop.Stop()
		if next.browsing {
			stopStagger()
			returning = true
			return
		}
		if next.size.Height <= 0 {
			return
		}
		target, reduced = next.target, next.reduced
		gentle = target.gentle || returning || target.line < previous.line || target.line > previous.line+1
		stagger = staggerLyrics && placed && !reduced && !gentle && target.line == previous.line+1
		if !stagger {
			stopStagger()
		}
		returning = false
		attempts, corrections, estimateUsed = 0, 0, false
		loop.Start()
	})
	attachLyricBrowsing(viewport, scroll, browsing, func() {
		// 原生惯性滚动可能只改变列表偏移，未触发外层触摸回调。
		// 停稳后按最新播放行重新定位，即使期间没有换行。
		if placed && !loop.Running() && !scroll.Scrolling() {
			attempts, corrections, estimateUsed = 0, 0, false
			gentle, stagger = true, false
			loop.Start()
		}
	})
}

func attachLyricBrowsing(viewport ui.Element, scroll *ui.ScrollState, browsing *ui.Signal[bool], realign func()) {
	view := ui.Current()
	cancelResume := func() {}
	touches := make(map[uint64]bool)
	ui.OnCleanup(func() { cancelResume() })
	scheduleResume := func() {
		cancelResume()
		if len(touches) == 0 && (browsing.Peek() || !scroll.Scrolling()) {
			cancelResume = view.After(500*time.Millisecond, func() {
				if browsing.Peek() {
					browsing.Set(false)
				} else {
					realign()
				}
			})
		}
	}
	viewport.OnScroll(func(event ui.ScrollEvent) bool {
		if event.DY != 0 {
			browsing.Set(true)
			scheduleResume()
		}
		return false
	}).OnTouch(func(touch ui.Touch) {
		switch touch.Phase {
		case ui.TouchBegan:
			touches[touch.ID] = true
			cancelResume()
		case ui.TouchMoved:
			dx, dy := math.Abs(float64(touch.X-touch.StartX)), math.Abs(float64(touch.Y-touch.StartY))
			if dy >= 6 && dy > dx {
				browsing.Set(true)
			}
		case ui.TouchEnded, ui.TouchCanceled:
			delete(touches, touch.ID)
			scheduleResume()
		}
	})
	ui.Watch(scroll.Y, func(offset, previous float32) {
		if offset != previous {
			scheduleResume()
		}
	})
}

func visitLyricFragments(line lyricLine, visit func(string, *lyricWord)) {
	remaining := line.Text
	for index := range line.Syllables {
		word := &line.Syllables[index]
		i := strings.Index(remaining, word.Text)
		if i < 0 || word.Text == "" {
			continue
		}
		if i > 0 {
			visit(remaining[:i], nil)
		}
		visit(word.Text, word)
		remaining = remaining[i+len(word.Text):]
	}
	if remaining != "" {
		visit(remaining, nil)
	}
}
