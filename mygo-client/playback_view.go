package main

import (
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func queueButton(size float32, open func()) {
	mediaButton(func() string { return "播放队列" }, func() *ui.SVG { return queueIcon }, size, 18,
		func() bool { return false }, open)
}

func (v *screen) playerControls(id string, position func() int64, openQueue func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		v.seekBar(id, position)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(18), s.Justify(s.Center)).Children(func() {
			mediaButton(func() string { return "上一首" }, func() *ui.SVG { return previousIcon }, 48, 28, v.busy.Get, func() { v.send(control("previous")) })
			mediaButton(v.playPauseLabel, v.playPauseIcon, 48, 28, v.busy.Get, func() { v.send(control("toggle")) })
			mediaButton(func() string { return "下一首" }, func() *ui.SVG { return nextIcon }, 48, 28, v.busy.Get, func() { v.send(control("next")) })
			queueButton(40, openQueue)
		})
	})
}

func progressFraction(position, duration int64) float64 {
	if duration <= 0 {
		return 0
	}
	return min(1, max(0, float64(position)/float64(duration)))
}

func (v *screen) seekBar(id string, position func() int64) {
	value := ui.NewSignal(0.0)
	dragging := ui.NewSignal(false)
	var synced float64
	var dragDuration int64
	syncPlayer := func() {
		synced = progressFraction(position(), v.player.Get().DurationMs)
		value.Set(synced)
	}
	seek := func(fraction float64, duration int64) {
		if duration > 0 && !v.busy.Get() && v.player.Get().SongID == id {
			ms := int64(math.Round(min(1, max(0, fraction)) * float64(duration)))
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
	ui.SliderBase(value, 0.0, 1.0).Label("播放进度").
		Disabled(func() bool { return v.busy.Get() || v.player.Get().DurationMs <= 0 }).
		Style(s.Width(s.Fill), s.Height(20), s.Justify(s.Center)).OnPointer(func(event ui.PointerEvent) {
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
			ui.ProgressBar(value.Get).Style(s.Width(s.Fill), s.Height(4), s.Radius(2),
				s.Background(s.RGBA(255, 255, 255, 0.22)), s.TextColor(s.Hex("#ffffff")))
		})
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.TextColor(s.Palette.TextMuted), s.FontSize(13)).Children(func() {
		ui.Text(func() string {
			if dragging.Get() {
				return clock(int64(value.Get() * float64(dragDuration)))
			}
			return clock(position())
		})
		ui.Text(func() string { return clock(v.player.Get().DurationMs) })
	})
}

func (v *screen) queueSheet(open *ui.Signal[bool]) {
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.End), s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Label("播放队列").Style(s.Direction(s.Vertical), s.Width(s.Fill), s.MaxWidth(560), s.Height(s.Percent(64)),
			s.Background(s.Palette.Surface), s.Radius(24, 24, 0, 0), s.Padding(12), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(0, 8)).Children(func() {
				ui.Text("播放队列").Style(s.FontSize(20), s.FontWeight(s.Semibold))
				ui.Button("关闭").Style(flatControl()).OnClick(func() { open.Set(false) })
			})
			ids := ui.NewMemoFunc(func() []string { return v.player.Get().Queue }, slices.Equal)
			currentIndex := ui.NewMemo(func() int {
				state := v.player.Get()
				if state.QueueIndex != nil {
					return *state.QueueIndex
				}
				return slices.Index(ids.Get(), state.SongID)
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
			ui.DynamicOn(func() bool { return len(ids.Get()) == 0 }, func(empty bool) {
				if empty {
					ui.Text("播放队列为空").Style(s.Padding(8), s.TextColor(s.Palette.TextMuted))
					return
				}
				indices := ui.NewMemoFunc(func() []int {
					items := make([]int, len(ids.Get()))
					for i := range items {
						items[i] = i
					}
					return items
				}, slices.Equal)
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
						state := v.player.Get()
						if state.SongID == id && state.Song != nil {
							return *state.Song
						}
						return song{ID: id, Title: "未知曲目"}
					}, func(track song) {
						if track.ID != "" {
							action := command{path: "/player/queue-play", body: map[string]any{"songId": track.ID, "index": i}}
							v.songRowWithHighlight(track, action, func() bool { return currentIndex.Get() == i })
						}
					})
				}).RowHeight(songRowHeight).Style(s.Width(s.Fill), s.Grow(1), s.Height(0))
				if index := currentIndex.Get(); index >= 0 && index < len(ids.Get()) {
					list.ScrollTo(index, s.Center)
				}
			})
		})
	})
}
