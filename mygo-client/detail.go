package main

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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
	lyrics := ui.NewSignal(false)
	ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Button("返回曲库").OnClick(router.Back)
		ui.Text("正在播放").Style(s.Grow(1), s.FontSize(18), s.FontWeight(s.Bold))
		ui.Button(func() string {
			if lyrics.Get() {
				return "封面"
			}
			return "歌词"
		}).OnClick(func() { lyrics.Set(!lyrics.Get()) })
	})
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
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Text(func() string { return v.currentTrack().Title }).Style(s.FontWeight(s.Bold), s.FontSize(24), s.SingleLine(true))
			ui.Text(func() string { return v.currentTrack().Artist }).Style(s.SingleLine(true))
			ui.Text(func() string { return v.currentTrack().Album }).Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Justify(s.Center)).Children(func() {
			ui.DynamicOn(lyrics.Get, func(showLyrics bool) {
				if showLyrics {
					loadPart(id, loadLyrics, func(lines []lyricLine) { lyricsView(lines, func() int64 { return v.player.Get().PositionMs }) })
					return
				}
				ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					coverTile(id, 160, "无封面")
				})
			})
		})
		v.playerControls()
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
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Align(s.Center), s.Padding(8, 12), s.Gap(8), s.Radius(28), s.Background(s.Palette.Surface)).Children(func() {
		ui.DynamicOn(func() string { return v.player.Get().SongID }, func(id string) {
			coverTile(id, 40, "♪")
		})
		ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(2)).Children(func() {
			ui.Text(func() string {
				if title := v.currentTrack().Title; title != "" {
					return title
				}
				return "空空如也~"
			}).Style(s.SingleLine(true), s.FontWeight(s.Bold))
			ui.Text(func() string { return v.currentTrack().Artist }).Style(s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
		})
		noTrack := func() bool { return v.player.Get().SongID == "" }
		ui.Button("播放详情").Disabled(noTrack).OnClick(func() { router.Push("/player") })
		ui.Button(v.playPauseLabel).Disabled(func() bool { return noTrack() || v.busy.Get() }).OnClick(func() { v.send(control("toggle")) })
	})
}

func coverTile(id string, size float32, placeholder string) {
	ui.Box().Style(s.Width(size), s.Height(size), s.Radius(10), s.Background(s.Palette.Surface), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		fallback := func() { ui.Text(placeholder) }
		if id == "" {
			fallback()
			return
		}
		ui.Errored(func(error, func()) { fallback() }, func() {
			ui.Loading(fallback, func() {
				cover := ui.NewAsync(func() string { return id }, func(ctx context.Context, id string) (*ui.Bitmap, error) {
					ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
					defer cancel()
					return loadCover(ctx, id)
				})
				ui.Dynamic(func() {
					if bitmap := cover.Get(); bitmap != nil {
						ui.Image(bitmap).Fit(ui.Cover).Style(s.Width(size), s.Height(size), s.Radius(10))
					} else {
						fallback()
					}
				})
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
		ui.Column().Style(s.Width(s.Fill), s.Padding(9, 4)).Children(func() {
			ui.DynamicOn(func() bool { return current.Get() == i }, func(active bool) {
				label := ui.Text(lines[i].Text).Style(s.Width(s.Fill), s.FontSize(16))
				if active {
					label.Style(s.TextColor(s.Palette.Accent), s.FontWeight(s.Bold))
				}
			})
		})
	}).EstimatedRowHeight(42).Style(s.Width(s.Fill), s.Height(s.Fill))
	ui.Effect(func() {
		if i := current.Get(); i >= 0 {
			list.ScrollTo(i, s.Center)
		} else if lines[0].MS >= 0 {
			list.ScrollTo(0, s.Center)
		}
	})
}
