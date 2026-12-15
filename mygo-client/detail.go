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

// 每次切歌都创建新的组件作用域，避免异步刷新期间沿用上一首的结果。
func trackPart[T any](id string, fetch func(context.Context, string) (T, error), show func(T)) {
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
	ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Button("返回曲库").OnClick(router.Back)
		ui.Text("正在播放").Style(s.FontSize(18), s.FontWeight(s.Bold))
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
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
			ui.Box().Style(s.Width(96), s.Height(96), s.Radius(10), s.Background(s.Palette.Surface), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				trackPart(id, loadCover, func(bitmap *ui.Bitmap) {
					if bitmap == nil {
						ui.Text("无封面")
						return
					}
					ui.Image(bitmap).Fit(ui.Cover).Style(s.Width(96), s.Height(96), s.Radius(10))
				})
			})
			ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(5)).Children(func() {
				track := func() song {
					p := v.player.Get()
					if p.Song != nil {
						return *p.Song
					}
					return song{ID: id, Title: id}
				}
				ui.Text(func() string { return track().Title }).Style(s.FontWeight(s.Bold), s.FontSize(19), s.MaxLines(2))
				ui.Text(func() string { return track().Artist }).Style(s.SingleLine(true))
				ui.Text(func() string { return track().Album }).Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Justify(s.Center)).Children(func() {
			trackPart(id, loadLyrics, func(lines []lyricLine) { lyricsView(lines, func() int64 { return v.player.Get().PositionMs }) })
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
