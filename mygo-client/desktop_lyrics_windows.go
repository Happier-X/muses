package main

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type lyricWindowState struct {
	enabled, locked, expanded bool
	font                      int
}

func (v *screen) desktopLyrics(artwork func(string) trackArtwork) {
	expanded := ui.NewSignal(false)
	wanted := ui.NewMemo(func() lyricWindowState {
		prefs := v.preferences.Get()
		return lyricWindowState{
			enabled:  prefs.DesktopLyrics,
			locked:   prefs.DesktopLocked,
			expanded: expanded.Get() && !prefs.DesktopLocked,
			font:     desktopLyricSize(prefs),
		}
	})
	var window *mygo.Window
	destroy := func() {
		if window != nil {
			old := window
			window = nil
			old.Destroy()
		}
	}
	ui.OnCleanup(destroy)
	ui.Watch(wanted.Get, func(target, _ lyricWindowState) {
		// 在主窗口本次渲染结束后创建或销毁独立窗口。
		go mygo.RunOnMain(func() {
			if v.viewContext.Err() != nil || target != wanted.Peek() {
				return
			}
			if !target.enabled {
				destroy()
				if expanded.Get() {
					expanded.Set(false)
				}
				return
			}
			if target.locked && expanded.Get() {
				expanded.Set(false)
			}
			height := desktopLyricHeight(target)
			if window == nil {
				area := mygo.Screen.PrimaryDisplay().WorkArea
				width := min(680, max(320, area.Width-32))
				position := &mygo.Point{X: area.X + (area.Width-width)/2, Y: max(area.Y, area.Y+area.Height-height-64)}
				created := mygo.NewWindow(mygo.WindowOptions{
					Title: "桌面歌词", Width: width, Height: height, Position: position,
					Frameless: true, Transparent: true, AlwaysOnTop: true, SkipTaskbar: true, Hidden: true,
					DisableResize: true, DisableMaximize: true, DisableMinimize: true, DisableShadow: true,
					IgnoreMouseEvents: target.locked, StateKey: "desktop-lyrics",
					Content: ui.View(func() { v.desktopLyricView(expanded, artwork) }),
				})
				window = created
				created.OnClose(func(event *mygo.CloseEvent) {
					event.PreventDefault()
					v.savePlaybackSetting("desktopLyrics", false)
				})
				resizeDesktopLyrics(created, height)
				created.ShowInactive()
			} else {
				window.SetIgnoreMouseEvents(target.locked)
				resizeDesktopLyrics(window, height)
			}
		})
	})
}

func desktopLyricSize(prefs playbackSettings) int {
	if prefs.DesktopFontSize == 0 {
		return 22
	}
	return max(14, min(prefs.DesktopFontSize, 40))
}

func desktopLyricHeight(target lyricWindowState) int {
	height := max(68, 2*target.font+24)
	if target.expanded {
		height += 118
	}
	return height
}

func resizeDesktopLyrics(window *mygo.Window, height int) {
	bounds := window.Bounds()
	if bounds.Height == height || bounds.Width <= 0 {
		return
	}
	area := mygo.Screen.DisplayNearestPoint(mygo.Point{X: bounds.X + bounds.Width/2, Y: bounds.Y + bounds.Height/2}).WorkArea
	if area.Height >= height && bounds.Y+height > area.Y+area.Height {
		window.SetPosition(bounds.X, area.Y+area.Height-height)
	}
	window.SetSize(bounds.Width, height)
}

func (v *screen) desktopLyricView(expanded *ui.Signal[bool], artwork func(string) trackArtwork) {
	ctx := ui.Current()
	ctx.Root().Style(s.Background(s.Transparent))
	background := func() s.Color {
		if ctx.Preferences().HighContrast || ctx.Preferences().ReduceTransparency {
			return s.RGB(0, 0, 0)
		}
		return s.RGBA(0, 0, 0, .01)
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(6), s.Padding(4, 8)).Children(func() {
		ui.Button("").Label(func() string {
			if expanded.Get() {
				return "收起歌词操作"
			}
			return "显示歌词操作"
		}).Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Radius(12), s.BorderWidth(0), s.Padding(0),
			s.Background(background), s.Hover(s.Background(background)), s.Pressed(s.Background(background)),
			s.Align(s.Center), s.Justify(s.Center)).
			OnClick(func() { expanded.Set(!expanded.Get()) }).Children(func() {
			ui.DynamicOn(func() string { return v.player.Get().SongID }, func(id string) {
				show := func(lines []lyricLine) {
					v.desktopLyricLines(id, lines, artwork, ctx.Preferences)
				}
				if id == "" {
					show(nil)
					return
				}
				ui.Errored(func(error, func()) { show(nil) }, func() {
					ui.Loading(func() { show(nil) }, func() {
						result := ui.NewAsync(func() string { return id }, func(ctx context.Context, key string) ([]lyricLine, error) {
							ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
							defer cancel()
							return loadLyrics(ctx, key)
						})
						ui.Dynamic(func() { show(result.Get()) })
					})
				})
			})
		})
		ui.DynamicOn(func() bool { return expanded.Get() && !v.preferences.Get().DesktopLocked }, func(visible bool) {
			if visible {
				v.desktopLyricControls()
			}
		})
	})
}

type desktopLyricLine struct {
	primary, secondary string
	line               *lyricLine
}

func selectDesktopLyric(lines []lyricLine, position int64, track song, translation bool) desktopLyricLine {
	if idx := activeLine(lines, position); idx >= 0 && lines[idx].Text != "" {
		active := lines[idx]
		var secondary string
		if translation {
			secondary = active.Translation
		}
		return desktopLyricLine{active.Text, secondary, &active}
	}
	title := track.Title
	if title == "" {
		title = "Muses"
	}
	return desktopLyricLine{primary: title, secondary: track.Artist}
}

func (v *screen) desktopLyricLines(id string, lines []lyricLine, artwork func(string) trackArtwork, preferences func() ui.Preferences) {
	position := func() int64 { return 0 }
	if len(lines) > 0 && lines[0].MS >= 0 {
		position = v.lyricPosition(id)
	}
	font := func() float32 { return float32(desktopLyricSize(v.preferences.Get())) }
	line := func() desktopLyricLine {
		prefs := v.preferences.Get()
		return selectDesktopLyric(lines, position(), v.currentTrack(), prefs.Translation)
	}
	tint := func() s.Color {
		if preferences().HighContrast {
			return s.RGB(255, 255, 255)
		}
		return desktopLyricTint(v.preferences.Get().DesktopColor, artwork(id).tint)
	}
	shadow := ui.TextShadow(0, .75, 3, s.RGBA(0, 0, 0, .55))
	ui.Column().Style(s.Width(s.Fill), s.Padding(4, 10), s.Gap(2)).Children(func() {
		ui.Spans(func() []ui.Span {
			current := line()
			if current.line != nil && len(current.line.Syllables) > 0 {
				return lyricSpans(*current.line, position(), tint(), s.RGBA(255, 255, 255, .45))
			}
			return []ui.Span{{Text: current.primary, Style: s.TextColor(tint())}}
		}).Label(func() string { return line().primary }).Style(s.Width(s.Fill), s.FontSize(font), s.FontWeight(s.Semibold),
			shadow, s.TextAlign(s.Center), s.SingleLine(true))
		ui.DynamicOn(func() bool { return line().secondary != "" }, func(visible bool) {
			if visible {
				ui.Text(func() string { return line().secondary }).Style(s.Width(s.Fill),
					s.FontSize(func() float32 { return font() * .64 }), s.TextColor(tint), shadow, s.TextAlign(s.Center), s.SingleLine(true))
			}
		})
	})
}

func desktopLyricTint(argb uint32, accent s.Color) s.Color {
	if argb != 0 {
		return s.RGB(uint8(argb>>16), uint8(argb>>8), uint8(argb))
	}
	if !accent.IsSet() {
		return s.RGB(255, 255, 255)
	}
	recoverChannel := func(value uint8) float64 { return max(0, min(1, (float64(value)/255-.78)/.22)) }
	r, g, b := recoverChannel(accent.R), recoverChannel(accent.G), recoverChannel(accent.B)
	peak := max(r, g, b)
	if peak <= .02 {
		return s.RGB(255, 255, 255)
	}
	vivid := func(channel float64) uint8 { return uint8(math.Round(255 * (.18 + .82*channel/peak))) }
	return s.RGB(vivid(r), vivid(g), vivid(b))
}

func (v *screen) desktopLyricControls() {
	ui.Themed(ui.DarkTheme()).Style(s.Width(s.Fill), s.Height(112), s.Radius(12), s.Background(s.Hex("#202127"))).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(6, 8), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Box().DragWindow().Style(s.Grow(1), s.Width(0), s.Height(32), s.Justify(s.Center)).Children(func() {
					ui.Text("拖动歌词窗口").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				ui.Button("锁定").Label("锁定歌词并允许鼠标穿透").Style(flatControl()).Disabled(v.settingsBusy.Get).
					OnClick(func() { v.savePlaybackSetting("desktopLocked", true) })
				ui.Button("关闭").Label("关闭桌面歌词").Style(flatControl()).Disabled(v.settingsBusy.Get).
					OnClick(func() { v.savePlaybackSetting("desktopLyrics", false) })
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
				mediaButton(func() string { return "上一首" }, func() *ui.SVG { return previousIcon }, 36, 18, v.busy.Get, func() { v.send(control("previous")) })
				mediaButton(v.playPauseLabel, v.playPauseIcon, 36, 18, v.busy.Get, func() { v.send(control("toggle")) })
				mediaButton(func() string { return "下一首" }, func() *ui.SVG { return nextIcon }, 36, 18, v.busy.Get, func() { v.send(control("next")) })
				size := func() int { return desktopLyricSize(v.preferences.Get()) }
				ui.Button("−").Label("缩小歌词").Style(flatControl()).Disabled(func() bool { return v.settingsBusy.Get() || size() <= 14 }).
					OnClick(func() { v.savePlaybackSetting("desktopFontSize", size()-2) })
				ui.Text(func() string { return fmt.Sprint(size()) })
				ui.Button("+").Label("放大歌词").Style(flatControl()).Disabled(func() bool { return v.settingsBusy.Get() || size() >= 40 }).
					OnClick(func() { v.savePlaybackSetting("desktopFontSize", size()+2) })
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
				for _, choice := range []struct {
					label string
					argb  uint32
				}{{"自动", 0}, {"蓝色", 0xff007aff}, {"绿色", 0xff00c853}, {"红色", 0xffe53935}, {"白色", 0xffffffff}} {
					ui.Button(choice.label).Label("歌词颜色 "+choice.label).Style(flatControl(), s.Height(26),
						s.TextColor(func() s.Color {
							if v.preferences.Get().DesktopColor == choice.argb {
								return s.Palette.Accent
							}
							return s.Palette.Text
						})).Disabled(v.settingsBusy.Get).OnClick(func() { v.savePlaybackSetting("desktopColor", choice.argb) })
				}
			})
		})
	})
}
