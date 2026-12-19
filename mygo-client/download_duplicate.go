package main

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func downloadDuplicateDialog() {
	view := ui.Current()
	ctx, cancel := context.WithCancel(context.Background())
	cancelPoll := func() {}
	ui.OnCleanup(func() {
		cancel()
		cancelPoll()
	})
	prompt := ui.NewSignal(downloadDuplicate{})
	busy := ui.NewSignal(false)
	var answeredID string
	var poll func()
	schedule := func() { cancelPoll = view.After(2*time.Second, poll) }
	poll = func() {
		if busy.Peek() {
			schedule()
			return
		}
		go func() {
			request, stop := context.WithTimeout(ctx, 3*time.Second)
			defer stop()
			var next downloadDuplicate
			err := call(request, downloadsPath, map[string]string{"action": "duplicate"}, &next)
			view.Post(func() {
				if ctx.Err() != nil {
					return
				}
				if err == nil && !busy.Peek() && (next.ID == "" || next.ID != answeredID) {
					prompt.Set(next)
				}
				schedule()
			})
		}()
	}
	schedule()
	ui.DynamicOn(prompt.Get, func(item downloadDuplicate) {
		if item.ID == "" {
			return
		}
		open := ui.NewSignal(true)
		failure := ui.NewSignal("")
		respond := func(action string) {
			if busy.Peek() || prompt.Peek().ID != item.ID {
				return
			}
			busy.Set(true)
			failure.Set("")
			go func() {
				request, stop := context.WithTimeout(ctx, 12*time.Second)
				defer stop()
				var result downloadQueue
				err := call(request, downloadsPath, map[string]string{"action": action, "id": item.ID}, &result)
				view.Post(func() {
					if ctx.Err() != nil {
						return
					}
					busy.Set(false)
					if err != nil {
						failure.Set(err.Error())
						return
					}
					answeredID = item.ID
					prompt.Set(downloadDuplicate{})
				})
			}()
		}
		ui.Watch(open.Get, func(visible, _ bool) {
			if !visible {
				open.Set(true)
				respond("decline")
			}
		})
		ui.Dialog(open, func(panel ui.Element) {
			panel.Label("曲库已存在这首歌").Style(s.Width(s.Fill), s.MaxWidth(420), s.Padding(24), s.Gap(12)).Children(func() {
				ui.Text("曲库已存在这首歌").Style(s.FontSize(20), s.FontWeight(s.Semibold))
				ui.Text(item.Message).Style(s.Width(s.Fill))
				ui.Dynamic(func() { chartMessage(failure.Get()) })
				ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					size := s.Of(s.Width(0), s.Grow(1), s.Height(44))
					ui.Button("取消").Style(size).Disabled(busy.Get).OnClick(func() { respond("decline") }).AutoFocus()
					ui.PrimaryButton("确定").Style(size).Disabled(busy.Get).OnClick(func() { respond("confirm") })
				})
			})
		})
	})
}
