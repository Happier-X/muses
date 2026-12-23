package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

type desktopLyricPanel uint8

const (
	desktopLyricClosed desktopLyricPanel = iota
	desktopLyricControls
	desktopLyricStyle
)

const (
	desktopLyricWindowGap    = 6
	desktopLyricPanelGap     = 4
	desktopLyricPanelPadding = 8
	desktopLyricTitleHeight  = 32
	desktopLyricButtonHeight = 40
	desktopLyricFontHeight   = 36
)

func (panel desktopLyricPanel) height() int {
	if panel == desktopLyricClosed {
		return 0
	}
	height := 2*desktopLyricPanelPadding + desktopLyricTitleHeight + desktopLyricButtonHeight + desktopLyricPanelGap
	if panel == desktopLyricStyle {
		height += desktopLyricButtonHeight + desktopLyricFontHeight + 2*desktopLyricPanelGap
	}
	return height
}

type lyricWindowState struct {
	enabled, visible, locked bool
	panel                    desktopLyricPanel
	font                     int
}

type desktopLyricRequest struct {
	songID   string
	revision int64
}

type desktopLyricSnapshot struct {
	request desktopLyricRequest
	lines   []lyricLine
}

func (snapshot *desktopLyricSnapshot) matches(request desktopLyricRequest) bool {
	return request.songID != "" && snapshot != nil && snapshot.request == request
}

func (v *screen) desktopLyrics(artwork func(string) trackArtwork) {
	panel := ui.NewSignal(desktopLyricClosed)
	request := ui.NewMemo(func() desktopLyricRequest {
		if !v.preferences.Get().DesktopLyrics {
			return desktopLyricRequest{}
		}
		player := v.player.Get()
		return desktopLyricRequest{player.SongID, player.TagsRevision}
	})
	snapshot := ui.NewSignal[*desktopLyricSnapshot](nil)
	stop := func() {}
	ui.OnCleanup(func() { stop() })
	ui.Watch(request.Get, func(key, _ desktopLyricRequest) {
		stop()
		if key.songID == "" {
			snapshot.Set(nil)
			return
		}
		snapshot.Set(&desktopLyricSnapshot{request: key})
		ctx, cancel := context.WithCancel(v.viewContext)
		stop = cancel
		go func() {
			lookup, finish := context.WithTimeout(ctx, 12*time.Second)
			defer finish()
			lines, _ := loadLyrics(lookup, key.songID)
			mygo.RunOnMain(func() {
				if ctx.Err() == nil && request.Peek() == key {
					snapshot.Set(&desktopLyricSnapshot{request: key, lines: lines})
				}
			})
		}()
	})
	wanted := ui.NewMemo(func() lyricWindowState {
		prefs := v.preferences.Get()
		visible := snapshot.Get().matches(request.Get())
		activePanel := panel.Get()
		if !visible || prefs.DesktopLocked {
			activePanel = desktopLyricClosed
		}
		return lyricWindowState{
			enabled: prefs.DesktopLyrics,
			visible: visible,
			locked:  prefs.DesktopLocked,
			panel:   activePanel,
			font:    desktopLyricSize(prefs),
		}
	})
	var window *mygo.Window
	var anchor desktopLyricAnchor
	var lastPosition *mygo.Point
	destroy := func() {
		if window != nil {
			old := window
			window = nil
			old.Destroy()
		}
	}
	ui.OnCleanup(destroy)
	ui.Watch(wanted.Get, func(target, _ lyricWindowState) {
		if v.lyricsVisible != nil {
			v.lyricsVisible.Set(target.visible)
		}
		if v.onLyricsVisible != nil {
			v.onLyricsVisible(target.visible)
		}
		// 在主窗口本次渲染结束后创建或销毁独立窗口。
		go mygo.RunOnMain(func() {
			if v.viewContext.Err() != nil || target != wanted.Peek() {
				return
			}
			if !target.enabled {
				if window != nil {
					bounds := window.Bounds()
					if bounds.Width > 0 {
						lastPosition = &mygo.Point{X: bounds.X, Y: anchor.preferredY(bounds.Y)}
					}
				}
				destroy()
				panel.Set(desktopLyricClosed)
				return
			}
			if !target.visible {
				if window != nil {
					window.Hide()
				}
				panel.Set(desktopLyricClosed)
				return
			}
			if target.locked {
				panel.Set(desktopLyricClosed)
			}
			height := desktopLyricHeight(target)
			if window == nil {
				area := mygo.Screen.PrimaryDisplay().WorkArea
				if lastPosition != nil {
					area = mygo.Screen.DisplayNearestPoint(*lastPosition).WorkArea
				}
				width, position := desktopLyricPlacement(area, height, lastPosition)
				created := mygo.NewWindow(mygo.WindowOptions{
					Title: "Muses 桌面歌词", Width: width, Height: height, Position: &position,
					Frameless: true, Transparent: true, AlwaysOnTop: true, SkipTaskbar: true, Hidden: true,
					DisableResize: true, DisableMaximize: true, DisableMinimize: true, DisableFocus: true, DisableShadow: true,
					IgnoreMouseEvents: target.locked,
					Content:           ui.View(func() { v.desktopLyricView(panel, artwork, func() *mygo.Window { return window }, snapshot.Get) }),
				})
				window = created
				anchor = desktopLyricAnchor{}
				created.OnClose(func(event *mygo.CloseEvent) {
					event.PreventDefault()
					v.savePlaybackSetting("desktopLyrics", false)
				})
				resizeDesktopLyrics(created, height, &anchor)
				created.ShowInactive()
			} else {
				window.SetIgnoreMouseEvents(target.locked)
				resizeDesktopLyrics(window, height, &anchor)
				if !window.IsVisible() {
					window.ShowInactive()
				}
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
	if target.panel != desktopLyricClosed {
		height += desktopLyricWindowGap + target.panel.height()
	}
	return height
}

type desktopLyricAnchor struct {
	y, placed int
	adjusted  bool
}

func desktopLyricPlacement(area mygo.Rectangle, height int, previous *mygo.Point) (int, mygo.Point) {
	width := min(600, max(1, area.Width), max(320, area.Width-32))
	position := mygo.Point{X: area.X + (area.Width-width)/2, Y: area.Y + max(0, area.Height-height)}
	if previous != nil {
		position.X = min(max(area.X, previous.X), area.X+max(0, area.Width-width))
		position.Y = min(max(area.Y, previous.Y), position.Y)
	}
	return width, position
}

func (anchor desktopLyricAnchor) preferredY(current int) int {
	if anchor.adjusted && current == anchor.placed {
		return anchor.y
	}
	return current
}

func (anchor *desktopLyricAnchor) place(current, height, top, bottom int) int {
	anchor.y = anchor.preferredY(current)
	anchor.placed = min(max(top, bottom-height), max(top, anchor.y))
	anchor.adjusted = anchor.placed != anchor.y
	return anchor.placed
}

func resizeDesktopLyrics(window *mygo.Window, height int, anchor *desktopLyricAnchor) {
	bounds := window.Bounds()
	if bounds.Height == height || bounds.Width <= 0 {
		return
	}
	area := mygo.Screen.DisplayNearestPoint(mygo.Point{X: bounds.X + bounds.Width/2, Y: bounds.Y + bounds.Height/2}).WorkArea
	y := anchor.place(bounds.Y, height, area.Y, area.Y+area.Height)
	if y < bounds.Y {
		window.SetPosition(bounds.X, y)
	}
	window.SetSize(bounds.Width, height)
	if y > bounds.Y {
		window.SetPosition(bounds.X, y)
	}
}

const desktopLyricControlsTimeout = 8 * time.Second

func (v *screen) desktopLyricView(panel *ui.Signal[desktopLyricPanel], artwork func(string) trackArtwork, window func() *mygo.Window, snapshot func() *desktopLyricSnapshot) {
	ctx := ui.Current()
	ctx.Root().Style(s.Background(s.Transparent))
	var cancelHide func()
	stopHide := func() {
		if cancelHide != nil {
			cancelHide()
			cancelHide = nil
		}
	}
	ui.OnCleanup(stopHide)
	scheduleHide := func() {
		stopHide()
		if panel.Peek() == desktopLyricControls {
			cancelHide = ctx.After(desktopLyricControlsTimeout, func() {
				cancelHide = nil
				if panel.Peek() == desktopLyricControls && !v.preferences.Peek().DesktopLocked {
					panel.Set(desktopLyricClosed)
				}
			})
		}
	}
	ui.Watch(panel.Get, func(_, _ desktopLyricPanel) { scheduleHide() })
	background := func() s.Color {
		if ctx.Preferences().HighContrast || ctx.Preferences().ReduceTransparency {
			return s.RGB(0, 0, 0)
		}
		return s.RGBA(0, 0, 0, .01)
	}
	user32 := windows.NewLazySystemDLL("user32.dll")
	cursorPosition := user32.NewProc("GetCursorPos")
	windowRect := user32.NewProc("GetWindowRect")
	setWindowPos := user32.NewProc("SetWindowPos")
	var start struct{ X, Y int32 }
	var origin struct{ Left, Top, Right, Bottom int32 }
	pressed, dragged := false, false
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(desktopLyricWindowGap), s.Padding(4, 8)).Children(func() {
		ui.Button("").Label(func() string {
			if panel.Get() != desktopLyricClosed {
				return "收起歌词操作"
			}
			return "显示歌词操作"
		}).Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.Radius(12), s.BorderWidth(0), s.Padding(0),
			s.Background(background), s.Dynamic(func() s.Attr { return s.Hover(s.Background(background())) }), s.Dynamic(func() s.Attr { return s.Pressed(s.Background(background())) }),
			s.Align(s.Center), s.Justify(s.Center)).
			OnPointer(func(event ui.PointerEvent) {
				w := window()
				if event.Button != 0 || w == nil {
					return
				}
				switch event.Kind {
				case ui.PointerPress:
					ok, _, _ := cursorPosition.Call(uintptr(unsafe.Pointer(&start)))
					pressed, dragged = !v.preferences.Peek().DesktopLocked && ok != 0, false
					rectOK, _, _ := windowRect.Call(w.NativeHandle(), uintptr(unsafe.Pointer(&origin)))
					pressed = pressed && rectOK != 0
					if pressed {
						stopHide()
					}
				case ui.PointerMove:
					if !pressed || v.preferences.Peek().DesktopLocked {
						return
					}
					var cursor struct{ X, Y int32 }
					ok, _, _ := cursorPosition.Call(uintptr(unsafe.Pointer(&cursor)))
					if ok == 0 {
						return
					}
					dx, dy := int(cursor.X-start.X), int(cursor.Y-start.Y)
					dragged = dragged || math.Hypot(float64(dx), float64(dy)) >= 6
					if dragged {
						const keepSizeOrderAndFocus = 0x0001 | 0x0004 | 0x0010
						setWindowPos.Call(w.NativeHandle(), 0, uintptr(int(origin.Left)+dx), uintptr(int(origin.Top)+dy), 0, 0, keepSizeOrderAndFocus)
					}
				case ui.PointerRelease, ui.PointerCancel:
					if pressed {
						pressed = false
						scheduleHide()
						ctx.Post(func() {
							if !pressed {
								dragged = false
							}
						})
					}
				}
			}).OnClick(func() {
			if dragged {
				return
			}
			if v.preferences.Get().DesktopLocked {
				return
			}
			if panel.Get() == desktopLyricClosed {
				panel.Set(desktopLyricControls)
			} else {
				panel.Set(desktopLyricClosed)
			}
		}).Children(func() {
			ui.DynamicOn(snapshot, func(data *desktopLyricSnapshot) {
				if data != nil {
					v.desktopLyricLines(data.request.songID, data.lines, artwork, ctx.Preferences)
				}
			})
		})
		ui.DynamicOn(func() bool { return panel.Get() != desktopLyricClosed && !v.preferences.Get().DesktopLocked }, func(visible bool) {
			if visible {
				v.desktopLyricControls(panel, scheduleHide)
			}
		})
	})
}

type desktopLyricLine struct {
	primary, secondary string
	line               *lyricLine
}

func selectDesktopLyric(lines []lyricLine, position int64, track song, translation bool) desktopLyricLine {
	if idx := lyricLineAtStart(lines, position); idx >= 0 && strings.TrimSpace(lines[idx].Text) != "" {
		active := &lines[idx]
		var secondary string
		if translation && strings.TrimSpace(active.Translation) != "" {
			secondary = active.Translation
		}
		return desktopLyricLine{active.Text, secondary, active}
	}
	title := track.Title
	if strings.TrimSpace(title) == "" {
		title = "Muses"
	}
	artist := track.Artist
	if strings.TrimSpace(artist) == "" {
		artist = ""
	}
	return desktopLyricLine{primary: title, secondary: artist}
}

func (v *screen) desktopLyricLines(id string, lines []lyricLine, artwork func(string) trackArtwork, preferences func() ui.Preferences) {
	position := func() int64 { return 0 }
	if len(lines) > 0 && lines[0].MS >= 0 {
		position = v.lyricPosition(id)
	}
	font := func() float32 { return float32(desktopLyricSize(v.preferences.Get())) }
	line := ui.NewMemo(func() desktopLyricLine {
		prefs := v.preferences.Get()
		return selectDesktopLyric(lines, position(), v.currentTrack(), prefs.Translation)
	})
	tint := func(hasWords bool) s.Color {
		if preferences().HighContrast {
			return s.RGB(255, 255, 255)
		}
		prefs := v.preferences.Get()
		return desktopLyricTint(prefs.DesktopColor, artwork(id).tint, prefs.CoverContentColor, hasWords)
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(4, 10), s.Gap(2)).Children(func() {
		ui.DynamicOn(line.Get, func(current desktopLyricLine) {
			primary := lyricLine{Text: current.primary}
			if current.line != nil {
				primary = desktopTimedLyric(*current.line)
			}
			desktopLyricMarquee(primary, font, s.FontWeight(s.Semibold), func() s.Color {
				return tint(len(primary.Syllables) > 0)
			}, position)
			if current.secondary != "" {
				desktopLyricMarquee(lyricLine{Text: current.secondary}, func() float32 { return font() * .64 }, s.Attr{},
					func() s.Color { return tint(false) }, position)
			}
		})
	})
}

func desktopLyricTint(argb uint32, accent s.Color, coverAccent, hasWords bool) s.Color {
	if argb != 0 {
		return s.RGB(uint8(argb>>16), uint8(argb>>8), uint8(argb))
	}
	if coverAccent && accent.IsSet() {
		recoverChannel := func(value uint8) float64 { return max(0, min(1, (float64(value)/255-.78)/.22)) }
		r, g, b := recoverChannel(accent.R), recoverChannel(accent.G), recoverChannel(accent.B)
		peak := max(r, g, b)
		if peak <= .02 {
			return s.RGB(255, 255, 255)
		}
		vivid := func(channel float64) uint8 { return uint8(math.Round(255 * (.18 + .82*channel/peak))) }
		return s.RGB(vivid(r), vivid(g), vivid(b))
	}
	if hasWords {
		return s.RGB(0x7f, 0xd4, 0xff)
	}
	return s.RGB(255, 255, 255)
}

var (
	desktopLyricCloseIcon = playbackIcon("M6 4l6 6 6-6 2 2-6 6 6 6-2 2-6-6-6 6-2-2 6-6-6-6z")
	desktopLyricLockIcon  = playbackIcon("M7 10V7a5 5 0 0 1 10 0v3h1a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2h1zm2 0h6V7a3 3 0 0 0-6 0v3zm2 4v3h2v-3z")
	desktopLyricStyleIcon = playbackIcon("M3 6h5V4h2v2h11v2H10v2H8V8H3zm0 5h11V9h2v2h5v2h-5v2h-2v-2H3zm0 5h5v-2h2v2h11v2H10v2H8v-2H3z")
)

func (v *screen) desktopLyricControls(panel *ui.Signal[desktopLyricPanel], scheduleHide func()) {
	editing := func() bool { return panel.Get() == desktopLyricStyle }
	ui.Themed(musesTheme(ui.DarkTheme())).Style(s.Width(s.Fill), s.Radius(12), s.Background(s.Palette.Surface),
		s.Height(func() float32 { return float32(panel.Get().height()) })).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(desktopLyricPanelPadding), s.Gap(desktopLyricPanelGap)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(desktopLyricTitleHeight), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Box().Style(s.Grow(1), s.Width(0), s.Height(s.Fill), s.Justify(s.Center), s.Padding(0, 8)).Children(func() {
					ui.DynamicOn(func() string {
						if title := v.currentTrack().Title; title != "" {
							return title
						}
						return "Muses"
					}, func(title string) {
						repeatingText(title, 14, 22, func() s.Color { return s.Palette.Text }, func() bool { return true },
							s.Width(s.Fill), s.Attr{})
					})
				})
				mediaButton(func() string { return "关闭桌面歌词" }, func() *ui.SVG { return desktopLyricCloseIcon },
					desktopLyricTitleHeight, 16, v.settingsBusy.Get, func() { v.savePlaybackSetting("desktopLyrics", false) })
			})
			ui.Row().Style(s.Width(s.Fill), s.Height(desktopLyricButtonHeight), s.Align(s.Center), s.Justify(s.SpaceEvenly)).Children(func() {
				mediaButton(func() string { return "锁定歌词并允许鼠标穿透" }, func() *ui.SVG { return desktopLyricLockIcon },
					desktopLyricButtonHeight, 18, v.settingsBusy.Get, func() { v.savePlaybackSetting("desktopLocked", true) })
				mediaButton(func() string { return "上一首" }, func() *ui.SVG { return previousIcon },
					desktopLyricButtonHeight, 18, v.busy.Get, func() {
						v.send(control("previous"))
						scheduleHide()
					})
				mediaButton(v.playPauseLabel, v.playPauseIcon, desktopLyricButtonHeight, 18, v.busy.Get, func() {
					v.send(control("toggle"))
					scheduleHide()
				})
				mediaButton(func() string { return "下一首" }, func() *ui.SVG { return nextIcon },
					desktopLyricButtonHeight, 18, v.busy.Get, func() {
						v.send(control("next"))
						scheduleHide()
					})
				ui.Button("").Label(func() string {
					if editing() {
						return "收起歌词样式"
					}
					return "调整歌词样式"
				}).Checked(editing).
					Style(flatControl(), s.Size(desktopLyricButtonHeight), s.Padding(0), s.Radius(20),
						s.Align(s.Center), s.Justify(s.Center)).
					OnClick(func() {
						if editing() {
							panel.Set(desktopLyricControls)
						} else {
							panel.Set(desktopLyricStyle)
						}
					}).Children(func() {
					ui.Icon(desktopLyricStyleIcon).Style(s.FontSize(18), s.TextColor(func() s.Color {
						if editing() {
							return s.Palette.Accent
						}
						return s.Palette.Text
					}))
				})
			})
			ui.DynamicOn(editing, func(visible bool) {
				if visible {
					v.desktopLyricStyleControls()
				}
			})
		})
	})
}

func (v *screen) desktopLyricStyleControls() {
	auto := func() bool { return v.preferences.Get().DesktopColor == 0 }
	ui.Row().Style(s.Width(s.Fill), s.Height(desktopLyricButtonHeight), s.Align(s.Center), s.Justify(s.SpaceEvenly)).Children(func() {
		for _, choice := range []struct {
			label string
			argb  uint32
		}{{"蓝色", 0xff007aff}, {"绿色", 0xff00c853}, {"红色", 0xffe53935}, {"白色", 0xffffffff}} {
			selected := func() bool { return v.preferences.Get().DesktopColor == choice.argb }
			ui.Button("").Label("歌词颜色 "+choice.label).Tooltip(choice.label).Checked(selected).Disabled(v.settingsBusy.Get).
				Style(flatControl(), s.Size(desktopLyricButtonHeight), s.Padding(0), s.Radius(20),
					s.Align(s.Center), s.Justify(s.Center)).
				OnClick(func() { v.savePlaybackSetting("desktopColor", choice.argb) }).Children(func() {
				ui.Box().Style(s.Size(28), s.Padding(3), s.Radius(14), s.BorderWidth(2), s.BorderColor(func() s.Color {
					if selected() {
						return s.Palette.Accent
					}
					return s.Palette.Border
				})).Children(func() {
					ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(9), s.Background(desktopLyricTint(choice.argb, s.Color{}, false, false)))
				})
			})
		}
		ui.Button("").Label("跟随封面自动配色").Tooltip("自动配色").Checked(auto).Disabled(v.settingsBusy.Get).
			Style(flatControl(), s.Size(36), s.Padding(0)).
			OnClick(func() { v.savePlaybackSetting("desktopColor", 0) }).Children(func() {
			ui.Icon(refreshIcon).Style(s.FontSize(18), s.TextColor(func() s.Color {
				if auto() {
					return s.Palette.Accent
				}
				return s.Palette.Text
			}))
		})
	})
	size := func() int { return desktopLyricSize(v.preferences.Get()) }
	ui.Row().Style(s.Width(s.Fill), s.Height(desktopLyricFontHeight), s.Align(s.Center), s.Padding(0, 8), s.Gap(8)).Children(func() {
		ui.Text(func() string {
			if auto() {
				return "自动配色"
			}
			return "自选颜色"
		}).Style(s.Grow(1), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Button("−").Label("缩小歌词").Style(flatControl(), s.Size(desktopLyricFontHeight), s.Padding(0)).
			Disabled(func() bool { return v.settingsBusy.Get() || size() <= 14 }).
			OnClick(func() { v.savePlaybackSetting("desktopFontSize", max(14, size()-2)) })
		ui.Text(func() string { return fmt.Sprint(size()) }).Style(s.FontSize(14))
		ui.Button("+").Label("放大歌词").Style(flatControl(), s.Size(desktopLyricFontHeight), s.Padding(0)).
			Disabled(func() bool { return v.settingsBusy.Get() || size() >= 40 }).
			OnClick(func() { v.savePlaybackSetting("desktopFontSize", min(40, size()+2)) })
	})
}
