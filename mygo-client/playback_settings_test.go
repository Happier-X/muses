package main

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPlaybackSettingsReload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := &screen{
			viewContext:   t.Context(),
			preferences:   ui.NewSignalFunc(playbackSettings{Quality: "320k"}, nil),
			settingsBusy:  ui.NewSignal(false),
			settingsError: ui.NewSignal(playbackSettingsFailure{}),
		}
		tt := ui.NewTester(func() { v.settingsPost = ui.Current().Post }, 420, 300)
		defer checkAndCloseUI(t, tt)
		initial := v.settingsRevision
		var reads, writes int
		written := make(chan struct{}, 2)
		write := func(context.Context) error {
			writes++
			// 使用 synctest 虚拟时钟模拟写入接近原来的 12 秒超时。
			<-time.After(11 * time.Second)
			written <- struct{}{}
			return nil
		}
		read := func(ctx context.Context, prefs *playbackSettings) error {
			reads++
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) != 8*time.Second {
				t.Error("回读应有独立的超时")
			}
			if reads == 1 {
				return context.DeadlineExceeded
			}
			prefs.Quality = "flac"
			return nil
		}
		v.runPlaybackSettings(write, read)
		v.runPlaybackSettings(write, read)
		<-written
		flushUI(tt)
		if writes != 1 || !v.settingsError.Peek().reload || v.settingsBusy.Peek() || v.preferences.Peek().Quality != "320k" {
			t.Fatal("回读失败应保留旧值并允许只读重试")
		}
		v.runPlaybackSettings(nil, read)
		flushUI(tt)
		v.applyInitialPlaybackSettings(initial, playbackSettings{Quality: "旧值"})
		if writes != 1 || reads != 2 || v.settingsError.Peek().message != "" || v.preferences.Peek().Quality != "flac" {
			t.Fatal("重试重复写入或迟到的初始设置覆盖了最新音质")
		}
		v.applyInitialPlaybackSettings(v.settingsRevision, playbackSettings{Quality: "hires"})
		if v.preferences.Peek().Quality != "hires" {
			t.Fatal("重新打开设置时应应用最新配置")
		}
		v.runPlaybackSettings(func(context.Context) error { return context.Canceled }, read)
		flushUI(tt)
		if failure := v.settingsError.Peek(); failure.reload || failure.message == "" || reads != 2 {
			t.Fatal("写入失败不应继续回读")
		}
	})
}
