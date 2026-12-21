package main

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo"
)

//go:embed tray-icon.png
var trayIcon []byte

func installDesktopControls(window *mygo.Window, v *screen) {
	v.windowMaximized.Set(window.IsMaximized())
	window.OnMaximize(func() { v.windowMaximized.Set(true) })
	window.OnRestore(func() { v.windowMaximized.Set(false) })
	show := func() {
		if window.IsMinimized() {
			window.Restore()
		}
		window.Focus()
	}
	dispatch := func(action string) {
		if v.viewContext.Err() == nil && v.player.Get().SongID != "" {
			v.send(control(action))
		}
	}
	menu := func(label string, action func()) *mygo.MenuItem {
		return &mygo.MenuItem{Label: label, Click: func(*mygo.MenuItem, *mygo.Window) { action() }}
	}
	separator := func() *mygo.MenuItem { return &mygo.MenuItem{Type: mygo.MenuItemSeparator} }
	toggle := menu("播放", func() { dispatch("toggle") })
	previous := menu("上一首", func() { dispatch("previous") })
	next := menu("下一首", func() { dispatch("next") })
	lyrics := menu("歌词设置", func() {
		show()
		if v.openPlaybackSettings != nil {
			v.openPlaybackSettings()
		}
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID: "muses-playback", Icon: trayIcon, ToolTip: "Muses",
		Menu: mygo.NewMenu([]*mygo.MenuItem{menu("显示主窗口", show), toggle, previous, next, separator(), lyrics, separator(), menu("退出", mygo.App.Quit)}),
	})
	if err != nil {
		log.Printf("创建系统托盘失败：%v", err)
	} else {
		tray.OnClick(show)
		window.OnClosed(tray.Destroy)
	}
	v.onLyricsVisible = func(visible bool) {
		lyrics.SetEnabled(visible)
	}
	if v.lyricsVisible != nil {
		lyrics.SetEnabled(v.lyricsVisible.Get())
	}
	updates := make(chan state, 1)
	if hwnd := window.NativeHandle(); hwnd != 0 {
		go runSystemMediaControls(v.viewContext, hwnd, updates, dispatch)
	}
	v.onPlayback = func(current state) {
		toggle.SetEnabled(current.SongID != "")
		previous.SetEnabled(len(current.Queue) > 0)
		next.SetEnabled(len(current.Queue) > 0)
		if v.lyricsVisible != nil {
			lyrics.SetEnabled(v.lyricsVisible.Get())
		}
		label := "播放"
		if current.IsPlaying {
			label = "暂停"
		}
		toggle.SetLabel(label)
		select {
		case <-updates:
		default:
		}
		updates <- current
	}
	v.onPlayback(v.player.Get())
}
