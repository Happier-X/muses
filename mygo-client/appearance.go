package main

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const songRowHeight = 66

var (
	playerMotion = ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.CubicBezier(0, 0, 0.58, 1)}
	pressMotion  = ui.Animate(&ui.Transition{Pose: true, Colors: true, Animation: ui.Animation{Duration: 140 * time.Millisecond}})
	lyricMotion  = ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 180 * time.Millisecond}})
	coverMotion  = ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 180 * time.Millisecond}, ExitDuration: 140 * time.Millisecond})
	dockShadow   = s.Shadow(s.BoxShadow{Blur: 10, Color: s.RGBA(0, 0, 0, 0.2)})
	playerShade  = ui.GradientFill(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{At: 0, Color: s.Hex("#1a1e2e")}, {At: 0.5, Color: s.Hex("#0d0f1a")}, {At: 1, Color: s.Hex("#05070d")},
	}})
)

// 对应原 KMP 使用的 Miuix 0.9.4 默认明暗主题。
func musesTheme(base *ui.Theme) *ui.Theme {
	theme := base.WithAccent(s.Hex("#3482ff"))
	theme.Background = s.Hex("#f7f7f7")
	theme.Surface = s.Hex("#ffffff")
	theme.SurfaceHover = s.Hex("#f0f0f0")
	theme.SurfacePressed = s.Hex("#e8e8e8")
	theme.Text = s.Hex("#000000")
	theme.TextMuted = s.Hex("#8c93b0")
	theme.Border = s.Hex("#d9d9d9")
	if base.Dark {
		theme = theme.WithAccent(s.Hex("#277af7"))
		theme.Background = s.Hex("#000000")
		theme.Surface = s.Hex("#242424")
		theme.SurfaceHover = s.Hex("#2d2d2d")
		theme.SurfacePressed = s.Hex("#434343")
		theme.Text = s.Hex("#f2f2f2")
		theme.TextMuted = s.Hex("#787e96")
		theme.Border = s.Hex("#404040")
	}
	theme.AccentText = s.Hex("#ffffff")
	theme.Radius = 12
	return theme
}

func flatControl() s.Attr {
	return s.Of(s.Background(s.Transparent), s.BorderWidth(0), s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed), s.Scale(0.96)), pressMotion)
}

func songTitleWithPerformance(title, performance string, color func() s.Color, playing func() bool) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
		songRowText(title, 15, 20, color, playing, s.Shrink(1))
		ui.Text(performance).Style(s.Shrink(0), s.Padding(0, 4), s.FontSize(10), s.SingleLine(true),
			s.TextColor(s.Palette.Accent), s.Background(s.Palette.Surface), s.Radius(4))
	})
}

func songSubtitleWithBadges(subtitle, quality string, color func() s.Color, playing func() bool, liked bool) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(5)).Children(func() {
		if liked {
			ui.Text("♥").Style(s.Shrink(0), s.FontSize(12), s.TextColor(s.Palette.Accent))
		}
		if quality != "" {
			songQualityBadge(quality)
		}
		if subtitle != "" {
			songRowText(subtitle, 12, 16, color, playing, s.Of(s.Width(0), s.Grow(1)))
		}
	})
}

func songQualityBadge(label string) {
	ctx := ui.Current()
	colors := func() (s.Color, s.Color) {
		if ctx.Preferences().HighContrast {
			return s.Palette.Text, s.Palette.Surface
		}
		light, dark := s.Hex("#777c83"), s.Hex("#aeb2b8")
		switch label {
		case "HQ":
			light, dark = s.Hex("#20bc78"), s.Hex("#45d99a")
		case "SQ":
			light, dark = s.Hex("#ff8a16"), s.Hex("#ffb15c")
		case "Hi-Res":
			if ctx.Theme().Dark {
				return s.Hex("#eac66d"), s.Hex("#54421e")
			}
			return s.Hex("#ab812b"), s.Hex("#ffe793")
		}
		if ctx.Theme().Dark {
			return dark, dark.Alpha(.22)
		}
		return light, light.Alpha(.13)
	}
	ui.Text(label).Style(s.Shrink(0), s.Padding(1, 3), s.FontSize(10), s.FontWeight(s.Semibold), s.SingleLine(true), s.Radius(2),
		s.TextColor(func() s.Color { foreground, _ := colors(); return foreground }),
		s.Background(func() s.Color { _, background := colors(); return background }))
}

var chevronRightIcon = playbackIcon("M8.7 5.4 15.3 12l-6.6 6.6 1.4 1.4 8-8-8-8z")
var backIcon = playbackIcon("M20 11H7.8l4.6-4.6L11 5l-7 7 7 7 1.4-1.4L7.8 13H20z")
var refreshIcon = playbackIcon("M18.3 8A7 7 0 1 0 19 14h2a9 9 0 1 1-2-7.7V3h2v7h-7V8z")
var addIcon = playbackIcon("M11 5h2v6h6v2h-6v6h-2v-6H5v-2h6z")
var warningIcon = playbackIcon("M12 2 1 21h22L12 2zm0 4.5L18.5 19h-13L12 6.5zM11 10h2v5h-2zm0 7h2v2h-2z")

func passwordInput(value *ui.Signal[string], label string, placeholder func() string, blocked func() bool, field s.Attr) {
	visible := ui.NewSignal(false)
	ui.Watch(func() bool { return value.Get() == "" }, func(empty, _ bool) {
		if empty {
			visible.Set(false)
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.TextInput(value).Password(func() bool { return !visible.Get() }).Placeholder(placeholder).
			ReadOnly(blocked).Label(label).Style(field, s.Width(0), s.Grow(1))
		action := func() string {
			if visible.Get() {
				return "隐藏"
			}
			return "显示"
		}
		ui.Button(action).Label(func() string { return action() + label }).
			Style(flatControl(), s.Shrink(0), s.MinHeight(40)).
			Disabled(func() bool { return value.Get() == "" }).OnClick(func() { visible.Set(!visible.Peek()) })
	})
}

func detailTopBar(router *ui.Router, title, refreshLabel string, refreshing func() bool, refresh func()) {
	toolTopBar(router, title, nil, func() {
		mediaButton(func() string { return refreshLabel }, func() *ui.SVG { return refreshIcon }, 40, 22, refreshing, refresh)
	})
}

func toolTopBar(router *ui.Router, title string, backBlocked func() bool, actions func()) {
	if backBlocked == nil {
		backBlocked = func() bool { return false }
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(52), s.Shrink(0), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
		mediaButton(func() string { return "返回" }, func() *ui.SVG { return backIcon }, 40, 22, backBlocked, router.Back)
		ui.Text(title).Style(s.Width(0), s.Grow(1), s.FontSize(20), s.FontWeight(s.Semibold), s.SingleLine(true))
		if actions != nil {
			actions()
		}
	})
}

func toolActionSheet[T any](selected *ui.Signal[*T], label string, content func(*T, func()), dismissBlocked ...func() bool) {
	safe := ui.Current().SafeArea()
	ui.DynamicOn(selected.Get, func(item *T) {
		if item == nil {
			return
		}
		open := ui.NewSignal(true)
		closeSheet := func() {
			if selected.Peek() == item {
				selected.Set(nil)
			}
		}
		ui.Watch(open.Get, func(visible, _ bool) {
			if !visible {
				if len(dismissBlocked) > 0 && dismissBlocked[0]() {
					open.Set(true)
					return
				}
				closeSheet()
			}
		})
		ui.DialogBase(open, func(backdrop, panel ui.Element) {
			backdrop.Style(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.End), s.Background(s.RGBA(0, 0, 0, .4)))
			panel.Label(label).Style(s.Direction(s.Vertical), s.Width(s.Fill), s.MaxWidth(560), s.MaxHeight(s.Percent(85)),
				s.Overflow(s.Scroll), s.Background(s.Palette.Surface), s.Radius(24, 24, 0, 0), s.Padding(12), s.Gap(8),
				s.PaddingBottom(func() float32 { return 16 + safe.Get().Bottom }),
				songSheetMotion, s.Enter(s.Y(32), s.Opacity(0)), s.Exit(s.Y(32), s.Opacity(0))).Children(func() {
				content(item, closeSheet)
			})
		})
	})
}

var (
	playIcon      = playbackIcon("M6 4 Q6 2.8 7.2 3.5 L20.5 11.1 Q22 12 20.5 12.9 L7.2 20.5 Q6 21.2 6 20Z")
	pauseIcon     = playbackIcon("M6 4H9Q10 4 10 5V19Q10 20 9 20H6Q5 20 5 19V5Q5 4 6 4Z M15 4H18Q19 4 19 5V19Q19 20 18 20H15Q14 20 14 19V5Q14 4 15 4Z")
	previousIcon  = playbackIcon("M5 4H7Q8 4 8 5V19Q8 20 7 20H5Q4 20 4 19V5Q4 4 5 4Z M20 5V19Q20 20.5 18.5 19.6L9.5 12.8Q8.4 12 9.5 11.2L18.5 4.4Q20 3.5 20 5Z")
	nextIcon      = playbackIcon("M17 4H19Q20 4 20 5V19Q20 20 19 20H17Q16 20 16 19V5Q16 4 17 4Z M4 5Q4 3.5 5.5 4.4L14.5 11.2Q15.6 12 14.5 12.8L5.5 19.6Q4 20.5 4 19Z")
	queueIcon     = playbackIcon("M3 5h18v2H3z M3 11h18v2H3z M3 17h11v2H3z M17 15.5l4 2.5-4 2.5z")
	moreIcon      = playbackIcon("M5 10a2 2 0 1 0 0 4 2 2 0 0 0 0-4 M12 10a2 2 0 1 0 0 4 2 2 0 0 0 0-4 M19 10a2 2 0 1 0 0 4 2 2 0 0 0 0-4")
	repeatIcon    = playbackIcon("M4 7h12V3l5 5-5 5V9H6v3H4z M20 17H8v4l-5-5 5-5v4h10v-3h2z")
	repeatOneIcon = playbackIcon("M4 5h12V1l5 5-5 5V7H6v4H4z M20 19H8v4l-5-5 5-5v4h10v-4h2z M10 10l3-1v6h-2v-4l-1 1z")
	shuffleIcon   = playbackIcon("M3 6h4l4 4-1.5 1.5L6 8H3z M3 16h3l9-9h2V4l4 4-4 4V9h-1L7 18H3z M13 12.5l3 3.5h1v-3l4 4-4 4v-3h-2l-3.5-4z")
	orderIcon     = playbackIcon("M4 5h3v2H4z M9 5h11v2H9z M4 11h3v2H4z M9 11h11v2H9z M4 17h3v2H4z M9 17h11v2H9z")
)

func playbackIcon(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="` + path + `"/></svg>`))
}

func mediaButton(label func() string, icon func() *ui.SVG, size, glyph float32, disabled func() bool, click func()) {
	ui.Button("").Label(label).Disabled(disabled).Style(flatControl(), s.Size(size), s.MinWidth(size),
		s.Padding(0), s.Radius(size/2), s.Align(s.Center), s.Justify(s.Center)).OnClick(click).Children(func() {
		ui.Icon(icon).Style(s.FontSize(glyph), s.TextColor(s.Palette.Text))
	})
}
