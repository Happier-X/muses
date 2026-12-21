package main

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const desktopTitleBarHeight = 40

func titleOutlineIcon(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="` + path + `"/></svg>`))
}

var (
	titleMusicIcon    = titleOutlineIcon("M3 17a3 3 0 1 0 6 0a3 3 0 0 0 -6 0 M13 17a3 3 0 1 0 6 0a3 3 0 0 0 -6 0 M9 17v-13h10v13 M9 8h10")
	titleMinimizeIcon = titleOutlineIcon("M5 12h14")
	titleMaximizeIcon = titleOutlineIcon("M4 4h16v16h-16z")
	titleRestoreIcon  = titleOutlineIcon("M3 9.667a2.667 2.667 0 0 1 2.667 -2.667h8.666a2.667 2.667 0 0 1 2.667 2.667v8.666a2.667 2.667 0 0 1 -2.667 2.667h-8.666a2.667 2.667 0 0 1 -2.667 -2.667z M20 16c1.1 0 2 -.9 2 -2v-10c0 -1.1 -.9 -2 -2 -2h-10c-1.1 0 -2 .9 -2 2")
	titleCloseIcon    = titleOutlineIcon("M18 6l-12 12 M6 6l12 12")
)

func desktopTitleBar(window func() *mygo.Window, maximized *ui.Signal[bool]) {
	ui.Row().DragWindow().Style(s.Width(s.Fill), s.Height(desktopTitleBarHeight), s.Shrink(0),
		s.Align(s.Center), s.Background(s.Palette.Surface),
	).Children(func() {
		ui.Row().Style(s.Width(0), s.Grow(1), s.Height(s.Fill), s.Padding(0, 12, 0, 12),
			s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Box().Style(s.Size(20), s.Radius(6), s.Background(s.Palette.Accent),
				s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(titleMusicIcon).Style(s.FontSize(13), s.TextColor(s.Palette.AccentText))
			})
			ui.Text("Muses").Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
		})
		button := func(label func() string, icon func() *ui.SVG, action func(*mygo.Window), danger bool) ui.Element {
			var style s.Attr
			if danger {
				style = s.Of(s.Background(s.Transparent), s.BorderWidth(0), s.TextColor(s.Palette.TextMuted),
					s.Hover(s.Background(s.Palette.Danger), s.TextColor(s.Palette.AccentText)),
					s.Pressed(s.Background(s.Palette.Danger), s.TextColor(s.Palette.AccentText)))
			} else {
				style = s.Of(s.Background(s.Transparent), s.BorderWidth(0), s.TextColor(s.Palette.TextMuted),
					s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfaceHover)))
			}
			return ui.Button("").Label(label).Style(style, s.Width(46), s.Height(desktopTitleBarHeight), s.Radius(0),
				s.Padding(0), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).
				OnClick(func() {
					if w := window(); w != nil {
						action(w)
					}
				}).Children(func() {
				ui.Icon(icon).Style(s.FontSize(15))
			})
		}
		button(func() string { return "最小化窗口" }, func() *ui.SVG { return titleMinimizeIcon }, (*mygo.Window).Minimize, false)
		ui.DynamicOn(maximized.Get, func(max bool) {
			if max {
				button(func() string { return "还原窗口" }, func() *ui.SVG { return titleRestoreIcon },
					(*mygo.Window).ToggleMaximize, false).MaximizeButton()
				return
			}
			button(func() string { return "最大化窗口" }, func() *ui.SVG { return titleMaximizeIcon },
				(*mygo.Window).ToggleMaximize, false).MaximizeButton()
		})
		button(func() string { return "关闭窗口" }, func() *ui.SVG { return titleCloseIcon }, (*mygo.Window).Close, true)
	})
}
