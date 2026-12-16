package main

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var artworkRequests = make(chan struct{}, 4)

func loadCover(ctx context.Context, id string) (*ui.Bitmap, error) {
	var data []byte
	if err := media(ctx, "/cover", id, &data); err != nil || len(data) == 0 {
		return nil, err
	}
	return ui.DecodeBitmapScaled(data, 384)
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

func (v *screen) detail(router *ui.Router) {
	playerTheme := ui.DarkTheme()
	playerTheme.Background = s.Hex("#05070d")
	playerTheme.Surface = s.Hex("#1a1e2e")
	playerTheme.SurfaceHover = s.RGBA(255, 255, 255, 0.12)
	playerTheme.SurfacePressed = s.RGBA(255, 255, 255, 0.18)
	playerTheme.Text = s.RGBA(255, 255, 255, 0.95)
	playerTheme.TextMuted = s.RGBA(255, 255, 255, 0.60)
	ui.Themed(playerTheme).Style(s.Width(s.Fill), s.Height(s.Fill), playerShade).Children(func() {
		v.detailContent(router)
	})
}

func (v *screen) detailContent(router *ui.Router) {
	lyrics := ui.NewSignal(false)
	ui.DynamicOn(func() string {
		if router.Path() != "/player" {
			return ""
		}
		return v.player.Get().SongID
	}, func(id string) {
		if id == "" {
			ui.Text("未选曲")
			return
		}
		cover := artworkFor(id)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(8, 24, 16, 24), s.Gap(8)).Children(func() {
			ui.Loading(func() {}, func() {
				ui.Dynamic(func() {
					if bitmap := cover.Get(); bitmap != nil {
						fill := s.Of(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.Top(0), s.Left(0))
						ui.Image(bitmap).Fit(ui.Cover).Style(fill, s.Blur(28), s.Scale(1.08), s.Opacity(0.75), coverMotion, s.Enter(s.Opacity(0)))
						ui.Box().Style(fill, artworkShade, s.Opacity(0.75))
					}
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Height(40), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Button("返回曲库").Style(flatControl(), s.FontSize(14)).OnClick(router.Back)
				ui.Button(func() string {
					if lyrics.Get() {
						return "封面"
					}
					return "歌词"
				}).Style(flatControl(), s.FontSize(14)).OnClick(func() { lyrics.Set(!lyrics.Get()) })
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.Text(func() string { return v.currentTrack().Title }).Style(s.FontWeight(s.Semibold), s.FontSize(20), s.LineHeight(float32(26.0/20)), s.LetterSpacing(0.2), s.SingleLine(true))
				ui.Text(func() string { return v.currentTrack().Artist }).Style(s.FontSize(13), s.LineHeight(float32(18.0/13)), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				ui.Text(func() string { return v.currentTrack().Album }).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Height(0)).Children(func() {
				ui.DynamicOn(lyrics.Get, func(showLyrics bool) {
					direction := float32(-24)
					if showLyrics {
						direction = 24
					}
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
						ui.Animate(&ui.Transition{Animation: playerMotion, Opacity: true, Pose: true}),
						s.Enter(s.Of(s.X(direction), s.Opacity(0)))).Children(func() {
						if showLyrics {
							loadPart(id, loadLyrics, func(lines []lyricLine) { lyricsView(lines, func() int64 { return v.player.Get().PositionMs }) })
							return
						}
						artworkTile(cover.Get, "无封面", 12, ui.Contain, s.Height(s.Fill), s.Width(s.Fill), s.MaxWidth(420), s.MaxHeight(420))
					})
				})
			})
			v.playerControls()
		})
	})
}

func (v *screen) currentTrack() song {
	p := v.player.Get()
	if p.Song != nil {
		return *p.Song
	}
	return song{ID: p.SongID, Title: p.SongID}
}

func (v *screen) miniPlayer(router *ui.Router) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, 18), coverMotion, s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0))).Children(func() {
		noTrack := func() bool { return v.player.Get().SongID == "" }
		ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Align(s.Center), s.Padding(0, 12), s.Gap(2), s.Radius(28), s.Background(s.Palette.Surface), dockShadow).Children(func() {
			ui.Button("").Label("播放详情").Disabled(noTrack).Style(flatControl(), s.Grow(1), s.Width(0), s.Height(48), s.Padding(0), s.Radius(24)).
				OnClick(func() { router.Push("/player") }).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
						ui.DynamicOn(func() string { return v.player.Get().SongID }, func(id string) { coverTile(id, 40, 8, "♪") })
						ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(3)).Children(func() {
							ui.Text(func() string {
								if title := v.currentTrack().Title; title != "" {
									return title
								}
								return "空空如也~"
							}).Style(s.FontSize(15), s.LineHeight(1.25), s.SingleLine(true), s.FontWeight(s.Semibold))
							ui.Text(func() string { return v.currentTrack().Artist }).Style(s.FontSize(13), s.LineHeight(1.3), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
						})
					})
				})
			mediaButton(v.playPauseLabel, v.playPauseIcon, 40, 18, func() bool { return noTrack() || v.busy.Get() }, func() { v.send(control("toggle")) })
		})
	})
}

func artworkFor(id string) *ui.Async[*ui.Bitmap] {
	return ui.NewAsync(func() string { return id }, func(ctx context.Context, id string) (*ui.Bitmap, error) {
		select {
		case artworkRequests <- struct{}{}:
			defer func() { <-artworkRequests }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		bitmap, _ := loadCover(ctx, id)
		return bitmap, nil
	})
}

func coverTile(id string, size, radius float32, placeholder string) {
	collectionArtwork(id, placeholder, radius, s.Size(size))
}

func collectionArtwork(id string, placeholder string, radius float32, size s.Attr) {
	if id == "" {
		artworkTile(func() *ui.Bitmap { return nil }, placeholder, radius, ui.Cover, size)
		return
	}
	cover := artworkFor(id)
	artworkTile(cover.Get, placeholder, radius, ui.Cover, size)
}

func artworkTile(bitmap func() *ui.Bitmap, placeholder string, radius float32, fit ui.Fit, size ...s.Attr) {
	ui.Box().Style(s.Of(size...), s.Radius(radius), s.Background(s.Palette.Background), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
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

func lyricsView(lines []lyricLine, position func() int64) {
	if len(lines) == 0 {
		ui.Text("暂无歌词").Style(s.TextColor(s.Palette.TextMuted))
		return
	}
	current := ui.NewMemo(func() int { return activeLine(lines, position()) })
	rows := make([]int, len(lines))
	for i := range rows {
		rows[i] = i
	}
	list := ui.List(rows, func(i int) int { return i }, func(i int, _ ui.ListRow) {
		ui.Column().Style(s.Width(s.Fill), s.Padding(14, 0)).Children(func() {
			ui.Text(lines[i].Text).Style(s.Width(s.Fill), s.FontSize(24), s.LineHeight(1.2), s.FontWeight(s.Semibold), lyricMotion,
				s.TextColor(func() s.Color {
					if current.Get() == i {
						return s.Hex("#ffffff")
					}
					return s.RGBA(255, 255, 255, 0.60)
				}))
		})
	}).EstimatedRowHeight(57).Style(s.Width(s.Fill), s.Height(s.Fill))
	ui.Effect(func() {
		if i := current.Get(); i >= 0 {
			list.ScrollTo(i, s.Center)
		} else if lines[0].MS >= 0 {
			list.ScrollTo(0, s.Center)
		}
	})
}
