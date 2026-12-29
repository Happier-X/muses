package main

import (
	"encoding/json"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (v *screen) desktopLyrics(_ func(string) trackArtwork) {
	off := mygo.Native("muses").On("desktopLyricsChanged", func(data []byte) {
		var changed struct {
			DesktopLyrics bool
			DesktopLocked bool
		}
		if err := json.Unmarshal(data, &changed); err != nil || v.viewContext.Err() != nil {
			return
		}
		prefs := v.preferences.Peek()
		if prefs.DesktopLyrics == changed.DesktopLyrics && prefs.DesktopLocked == changed.DesktopLocked {
			return
		}
		prefs.DesktopLyrics, prefs.DesktopLocked = changed.DesktopLyrics, changed.DesktopLocked
		v.settingsRevision++
		v.preferences.Set(prefs)
	})
	ui.OnCleanup(off)
}
