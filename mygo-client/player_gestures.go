package main

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func miniPlayerSwipe(currentSong func() string, open func(), skip func(string), content func()) {
	viewport := ui.Box().Style(s.Width(0), s.Grow(1), s.Height(48), s.Overflow(s.Clip))
	size := viewport.Size()
	offset, shown := ui.NewSignal(ui.Point{}), ui.NewSignal(ui.Point{})
	var pressedSong string
	var released bool
	var releaseOffset float32
	viewport.Children(func() {
		ui.DynamicOn(func() int {
			switch x := shown.Get().X; {
			case x < 0:
				return -1
			case x > 0:
				return 1
			default:
				return 0
			}
		}, func(direction int) {
			if direction == 0 {
				return
			}
			label, align := "下一曲", s.Start
			if direction > 0 {
				label, align = "上一曲", s.End
			}
			ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Height(s.Fill), s.Width(s.Fill), s.Direction(s.Horizontal),
				s.Left(func() float32 { return shown.Get().X - float32(direction)*(size.Get().Width+4) }),
				s.Align(s.Center), s.Justify(align), s.Padding(0, 4)).Children(func() {
				ui.Text(label).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.Button("").Label("播放详情").Disabled(func() bool { return currentSong() == "" }).OnClick(open).
			Style(flatControl(), s.Width(s.Fill), s.Height(s.Fill), s.Padding(0), s.Radius(8)).
			Draggable(offset, ui.DraggableOptions{
				Axis: s.Horizontal, Shown: shown,
				Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.CubicBezier(0, 0, 0.2, 1)},
				Snap: func(ui.Point) ui.Point {
					released = true
					releaseOffset = offset.Peek().X
					return ui.Point{}
				},
				OnDragEnd: func(velocity ui.Point) {
					if released && pressedSong != "" && pressedSong == currentSong() {
						if direction := miniPlayerSwipeDirection(releaseOffset, velocity.X); direction != "" {
							skip(direction)
						}
					}
					released = false
					offset.Set(ui.Point{})
				},
			}).OnPointer(func(event ui.PointerEvent) {
			if event.Kind == ui.PointerPress && event.Button == 0 {
				pressedSong = currentSong()
				released = false
			}
		}).Children(content)
	})
}

func miniPlayerSwipeDirection(offset, velocity float32) string {
	switch {
	case offset <= -48 || (offset <= -16 && velocity < -800):
		return "next"
	case offset >= 48 || (offset >= 16 && velocity > 800):
		return "previous"
	default:
		return ""
	}
}

func playerPager(lyrics *ui.Signal[bool], showCover, showLyrics func(), dismissPointer func(ui.PointerEvent)) {
	viewport := ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Overflow(s.Clip))
	size := viewport.Size()
	limits := &ui.Rect{}
	offset := ui.NewSignal(ui.Point{})
	shown := ui.NewSignal(ui.Point{})
	viewport.Children(func() {
		pager := ui.Row().Style(s.Width(s.Percent(200)), s.Height(s.Fill), s.Align(s.Stretch)).Draggable(offset, ui.DraggableOptions{
			Axis: s.Horizontal, Bounds: limits, Rigid: true, Animation: playerMotion, Shown: shown,
			Snap: func(projected ui.Point) ui.Point {
				width := size.Get().Width
				toLyrics := width > 0 && projected.X < -width/2
				lyrics.Set(toLyrics)
				if toLyrics {
					return ui.Point{X: -width}
				}
				return ui.Point{}
			},
		})
		if dismissPointer != nil {
			pager.OnPointer(dismissPointer)
		}
		pager.Children(func() {
			panel := s.Of(s.Width(s.Percent(50)), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center))
			ui.Column().Style(panel).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Hidden(func() bool {
					width := size.Get().Width
					return lyrics.Get() && width > 0 && shown.Get().X <= 1-width
				}).Children(showCover)
			})
			ui.Column().Style(panel).Children(func() {
				ui.DynamicOn(func() bool { return lyrics.Get() || shown.Get().X < -1 }, func(visible bool) {
					if visible {
						showLyrics()
					}
				})
			})
		})
	})
	type pagerLayout struct {
		width  float32
		lyrics bool
	}
	ui.Watch(func() pagerLayout { return pagerLayout{size.Get().Width, lyrics.Get()} }, func(layout, _ pagerLayout) {
		width := layout.width
		*limits = ui.Rect{X: -width, W: width}
		if layout.lyrics {
			offset.Set(ui.Point{X: -width})
		} else {
			offset.Set(ui.Point{})
		}
	})
}

type lyricDismissRegion struct {
	viewport ui.Element
	scroll   *ui.ScrollState
}

func canStartPlayerDismiss(y, height float32, scrolledLyrics bool) bool {
	return y >= 0 && y <= height-180 && !scrolledLyrics
}

func playerDismissThreshold(height float32) float32 {
	return float32(min(160, max(96, float64(height)*.18)))
}

func attachPlayerDismiss(page ui.Element, region *lyricDismissRegion, lyricsVisible func() bool, player *playerOverlay) func(ui.PointerEvent) {
	size := page.Size()
	const dragSlop = 6
	var start ui.Point
	var lastY, dragged float32
	var allowed, decided bool
	handle := func(event ui.PointerEvent) {
		if event.Button != 0 {
			return
		}
		switch event.Kind {
		case ui.PointerPress:
			start = event.Window
			lastY, dragged = start.Y, 0
			scrolledLyrics := lyricsVisible() && region.scroll != nil &&
				region.viewport.Bounds().Contains(start) && region.scroll.Y() > .5
			allowed = player.progress.Target() == 1 &&
				canStartPlayerDismiss(start.Y-page.Bounds().Y, size.Get().Height, scrolledLyrics)
			decided = false
		case ui.PointerMove:
			if !allowed {
				return
			}
			dx, dy := float64(event.Window.X-start.X), float64(event.Window.Y-start.Y)
			if decided {
				dragged = max(0, dragged+event.Window.Y-lastY)
			} else if math.Abs(dx) > dragSlop && math.Abs(dx) > math.Abs(dy) {
				allowed = false
				return
			} else if dy > dragSlop && dy > math.Abs(dx) {
				decided = true
				dragged = float32(dy) - dragSlop
			} else {
				return
			}
			lastY = event.Window.Y
			player.progress.Jump(1 - min(.999, dragged/max(1, size.Get().Height)))
		case ui.PointerRelease, ui.PointerCancel:
			if allowed && decided {
				player.settleDrag(event.Kind == ui.PointerRelease && dragged >= playerDismissThreshold(size.Get().Height))
			}
			allowed, decided = false, false
		}
	}
	// 保留竖向拖拽识别，让触屏能在横向翻页和下滑之间按方向选择。
	page.Draggable(nil, ui.DraggableOptions{Axis: s.Vertical, Bounds: &ui.Rect{}, Rigid: true, Animation: playerMotion}).
		OnPointer(handle)
	return handle
}
