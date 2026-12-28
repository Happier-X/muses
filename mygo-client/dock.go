package main

import (
	"net/url"
	"runtime"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const dockScrollSpace = 136
const desktopLayoutWidth = 900

func dockListPadding(spacing float32) s.Attr {
	safe := ui.Current().SafeArea()
	window := ui.Current().Size()
	return s.PaddingBottom(func() float32 {
		if runtime.GOOS == "windows" && window.Get().Width >= desktopLayoutWidth {
			return spacing
		}
		return dockScrollSpace + spacing + safe.Get().Bottom
	})
}

func desktopNavigation(router *ui.Router, query func() string, navigate func(string)) {
	view := ui.Current()
	ui.Column().Style(s.Width(184), s.Height(s.Fill), s.Shrink(0), s.Padding(12), s.Gap(6)).Children(func() {
		for _, tab := range append(slices.Clone(dockTabs), dockTab{"/search", "搜索", dockSearchIcon}) {
			active := func() bool { return dockSection(router.Path()) == tab.path }
			color := func() s.Color {
				if active() {
					return s.Palette.Accent
				}
				return s.Palette.Text
			}
			ui.Button("").Label(tab.label).Checked(active).Style(flatControl(), s.Width(s.Fill), s.Height(42),
				s.Radius(10), s.Padding(0, 14), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(12),
				s.Background(func() s.Color {
					if active() {
						return view.Theme().Resolve(s.Palette.Accent).Alpha(.14)
					}
					return s.Transparent
				}), s.Hover(s.Background(s.Palette.SurfaceHover))).OnClick(func() {
				if tab.path == "/search" {
					openDockSearch(router, query, navigate)
				} else if router.Path() != tab.path {
					navigate(tab.path)
				}
			}).Children(func() {
				ui.Icon(tab.icon).Style(s.FontSize(20), s.TextColor(color))
				ui.Text(tab.label).Style(s.FontSize(14), s.TextColor(color))
			})
		}
	})
}

// 列表末尾始终预留展开态空间，定位按钮则紧贴当前可见的迷你条。
func dockVisibleInset(compact bool, safeBottom float32) float32 {
	if compact {
		return 56 + 8 + safeBottom
	}
	return dockScrollSpace + safeBottom
}

func dockRoute(path string) string {
	switch path {
	case "/", "/albums", "/artists":
		return "/"
	case "/explore", "/mine", "/search":
		return path
	default:
		return ""
	}
}

func dockSection(path string) string {
	switch path {
	case "/collection":
		return "/"
	case "/charts", "/chart", "/recommendations":
		return "/explore"
	case "/sources", "/sources/webdav", "/sources/lx", "/online-sources",
		"/history", "/statistics", "/downloads", "/scrape", "/scrape-review",
		"/settings", "/webdav-sync", "/recommendation-settings", "/favorites":
		return "/mine"
	default:
		return dockRoute(path)
	}
}

func newDockRouter(target string) *ui.Router {
	router := ui.NewRouter(target)
	router.Animation = &playerMotion
	router.Transition = ui.PageAuto
	return router
}

func dockSwipePage(path string) bool {
	switch path {
	case "/collection", "/chart", "/charts", "/recommendations", "/online-sources",
		"/sources/lx", "/sources/webdav", "/statistics", "/downloads", "/history",
		"/settings", "/recommendation-settings", "/webdav-sync":
		return true
	}
	return false
}

func dockSwipeBack(page ui.Element, router *ui.Router, path string, back func()) {
	view := ui.Current()
	width := page.Size()
	offset := ui.NewAnimated(0, playerMotion)
	page.Style(ui.LivePose(ui.AnimatedPose{X: offset}))
	var start ui.Point
	var location string
	var tracking, committed bool
	var disposed bool
	var cancelReset func()
	ui.OnCleanup(func() {
		disposed = true
		if cancelReset != nil {
			cancelReset()
		}
	})
	ui.Watch(router.Location, func(_, _ string) {
		tracking = false
		if !committed {
			if cancelReset != nil {
				cancelReset()
				cancelReset = nil
			}
			offset.Jump(0)
		}
	})
	ui.Watch(offset.Settled, func(settled, _ bool) {
		if !settled || !committed {
			return
		}
		view.Post(func() {
			if disposed || !committed {
				return
			}
			if router.Location() == location && router.CanGoBack() {
				router.Back()
			}
			committed = false
			cancelReset = view.After(playerMotion.Duration, func() {
				cancelReset = nil
				offset.Jump(0)
			})
		})
	})
	ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(16), s.ZIndex(1)).
		IgnoreInput(func() bool { return router.Path() != path || !router.CanGoBack() }).
		Draggable(nil, ui.DraggableOptions{Axis: s.Horizontal, Bounds: &ui.Rect{}, Rigid: true}).
		OnPointer(func(event ui.PointerEvent) {
			if event.Button != 0 {
				return
			}
			switch event.Kind {
			case ui.PointerPress:
				tracking, start, location = !committed, event.Window, router.Location()
			case ui.PointerMove:
				if tracking {
					dx, dy := event.Window.X-start.X, event.Window.Y-start.Y
					if max(dy, -dy) > 8 && max(dy, -dy) > max(dx, -dx) {
						tracking = false
						offset.Set(0)
					} else {
						offset.Jump(min(width.Get().Width, max(0, dx)))
					}
				}
			case ui.PointerRelease:
				dx, dy := event.Window.X-start.X, event.Window.Y-start.Y
				accepted := tracking && dx >= 64 && dx > 2*max(dy, -dy) && router.Location() == location && router.CanGoBack()
				tracking = false
				if accepted && back == nil {
					committed = true
					offset.Set(width.Get().Width)
					return
				}
				offset.Set(0)
				if accepted {
					view.Post(func() {
						if !disposed && router.Path() == path {
							back()
						}
					})
				}
			case ui.PointerCancel:
				tracking = false
				offset.Set(0)
			}
		})
}

var dockLayoutMotion = ui.Animate(&ui.Transition{
	Animation: ui.Animation{Duration: 180 * time.Millisecond},
	Opacity:   true, ExitDuration: 140 * time.Millisecond,
})

func (v *screen) compactPlayerDock(router *ui.Router, libraryQuery func() string, navigate func(string), artwork func(string) trackArtwork, player *playerOverlay, iconScale func() float32, expand func()) {
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 18), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.DynamicOn(func() string { return dockSection(router.Path()) }, func(path string) {
			icon := dockSearchIcon
			for _, tab := range dockTabs {
				if tab.path == path {
					icon = tab.icon
					break
				}
			}
			dockCircle("展开导航", icon, 22, iconScale, func() bool { return false }, expand)
		})
		ui.Box().Style(s.Width(0), s.Grow(1), s.Height(s.Fill)).Children(func() {
			v.miniPlayerBar(artwork, nil, miniCompact, player, false)
		})
		dockSearchPill(router, libraryQuery, navigate, true, iconScale)
	})
}

func dockSearchButton(router *ui.Router, libraryQuery func() string, navigate func(string)) {
	dockSearchPill(router, libraryQuery, navigate, false, func() float32 { return 1 })
}

func dockSearchPill(router *ui.Router, libraryQuery func() string, navigate func(string), compact bool, scale func() float32) {
	searching := func() bool { return router.Path() == "/search" }
	size := float32(24)
	if compact {
		size = 22
	}
	dockCircle("搜索", dockSearchIcon, size, scale, func() bool { return !compact && searching() }, func() {
		openDockSearch(router, libraryQuery, navigate)
	})
}

func openDockSearch(router *ui.Router, libraryQuery func() string, navigate func(string)) {
	if router.Path() == "/search" {
		return
	}
	target := "/search"
	if router.Path() == "/" {
		if keyword := strings.TrimSpace(libraryQuery()); keyword != "" {
			target += "?keyword=" + url.QueryEscape(keyword)
		}
	}
	navigate(target)
}

func dockCircle(label string, icon *ui.SVG, size float32, scale func() float32, selected func() bool, action func()) {
	view := ui.Current()
	ui.Button("").Label(label).Checked(selected).
		Style(flatControl(), s.Size(56), s.Shrink(0), s.Padding(0), s.Radius(28), s.Align(s.Center), s.Justify(s.Center),
			s.Background(func() s.Color {
				if selected() {
					theme := view.Theme()
					return theme.Accent.Alpha(.15).Over(theme.Surface)
				}
				return s.Palette.Surface
			}), dockShadow).OnClick(action).Children(func() {
		ui.Icon(icon).Style(s.FontSize(size), s.Scale(scale), s.TextColor(func() s.Color {
			if selected() {
				return s.Palette.Accent
			}
			return s.Palette.Text
		}))
	})
}

func bindDockScroll(page ui.Element, scroll func() *ui.ScrollState, compact *ui.Signal[bool], enabled func() bool) {
	update := func(dy float32) {
		switch {
		case dy > 12:
			compact.Set(true)
		case dy < -16:
			compact.Set(false)
		}
	}
	page.OnScroll(func(event ui.ScrollEvent) bool {
		if enabled() && !event.Momentum && event.Mods&(ui.Shift|ui.Ctrl) == 0 &&
			max(event.DY, -event.DY) > max(event.DX, -event.DX) {
			update(event.DY)
		}
		return false
	})
	// 移动端框架把触屏拖动作为原生滚动处理。只在手指按住时跟随实际位移，抬手后的惯性不参与融合。
	touching := ui.NewSignal(false)
	page.ObserveInput(func(event ui.InputEvent) {
		if event.Kind == ui.InputPointerDown && event.Pointer == ui.PointerTouch {
			touching.Set(true)
		} else if event.Kind == ui.InputPointerUp && (event.Pointer == ui.PointerTouch || event.Canceled) {
			touching.Set(false)
		}
	})
	type position struct {
		scroll *ui.ScrollState
		y, end float32
		active bool
	}
	var travel float32
	ui.Watch(func() position {
		current := scroll()
		return position{current, current.Y(), current.MaxY(), enabled() && touching.Get() && !current.Scrolling()}
	}, func(current, previous position) {
		dy := current.y - previous.y
		// 切换底栏高度时，列表末尾会随可视区域变化而调整位置。
		clamped := current.end != previous.end && current.y == current.end && previous.y >= current.end
		if !current.active || !previous.active || current.scroll != previous.scroll || clamped {
			travel = 0
			return
		}
		if (travel > 0 && dy < 0) || (travel < 0 && dy > 0) {
			travel = 0
		}
		travel += dy
		if travel > 12 || travel < -16 {
			update(travel)
			travel = 0
		}
	})
}
