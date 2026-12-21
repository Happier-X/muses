package main

import (
	"net/url"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const dockScrollSpace = 136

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

var compactDockMotion = ui.Animate(&ui.Transition{
	Animation: ui.Animation{Duration: 140 * time.Millisecond},
	Opacity:   true, ExitDuration: -1,
})

func (v *screen) compactPlayerDock(router *ui.Router, libraryQuery func() string, navigate func(string), artwork func(string) trackArtwork, player *playerOverlay, expand func()) {
	path := dockSection(router.Path())
	icon := dockSearchIcon
	for _, tab := range dockTabs {
		if tab.path == path {
			icon = tab.icon
			break
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 18), s.Align(s.Center), s.Gap(8),
		compactDockMotion, s.Enter(s.Opacity(0))).Children(func() {
		dockCircle("展开导航", icon, func() bool { return false }, expand)
		ui.Box().Style(s.Width(0), s.Grow(1), s.Height(s.Fill)).Children(func() {
			v.miniPlayerBar(artwork, nil, true, player)
		})
		dockSearchButton(router, libraryQuery, navigate)
	})
}

func dockSearchButton(router *ui.Router, libraryQuery func() string, navigate func(string)) {
	searching := func() bool { return router.Path() == "/search" }
	dockCircle("搜索", dockSearchIcon, searching, func() {
		if searching() {
			return
		}
		target := "/search"
		if router.Path() == "/" {
			if keyword := strings.TrimSpace(libraryQuery()); keyword != "" {
				target += "?keyword=" + url.QueryEscape(keyword)
			}
		}
		navigate(target)
	})
}

func dockCircle(label string, icon *ui.SVG, selected func() bool, action func()) {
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
		ui.Icon(icon).Style(s.FontSize(24), s.TextColor(func() s.Color {
			if selected() {
				return s.Palette.Accent
			}
			return s.Palette.Text
		}))
	})
}

func watchDockScroll(scroll *ui.ScrollState, compact *ui.Signal[bool], enabled func() bool) {
	type position struct {
		y, end  float32
		enabled bool
	}
	var travel float32
	var lastMove time.Time
	ui.Watch(func() position {
		return position{scroll.Y(), scroll.MaxY(), enabled()}
	}, func(current, previous position) {
		dy := current.y - previous.y
		// 切换底栏高度时，列表末尾会随可视区域变化而调整位置。
		clamped := current.end != previous.end && current.y == current.end && previous.y >= current.end
		if !current.enabled || !previous.enabled || clamped {
			travel = 0
			return
		}
		if dy == 0 {
			return
		}
		now := time.Now()
		if now.Sub(lastMove) > 180*time.Millisecond || (travel > 0 && dy < 0) || (travel < 0 && dy > 0) {
			travel = 0
		}
		lastMove = now
		travel += dy
		switch {
		case travel > 12:
			compact.Set(true)
			travel = 0
		case travel < -16:
			compact.Set(false)
			travel = 0
		}
	})
}
