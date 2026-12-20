package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func feedbackSettings() {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	busy := ui.NewSignal(false)
	view := ui.Current()
	copyLogs := func() {
		if busy.Get() {
			return
		}
		busy.Set(true)
		go func() {
			request, stop := context.WithTimeout(ctx, 10*time.Second)
			defer stop()
			var result struct{ Text string }
			err := call(request, "/settings/error-log", nil, &result)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				if err != nil {
					view.Toast("读取报错日志失败，请重试")
					return
				}
				if result.Text == "" {
					view.Toast("暂无可复制的日志")
					return
				}
				data := transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte(result.Text))))
				if err := mygo.Clipboard.Write(data, mygo.ClipboardOptions{Concealed: true}); err != nil {
					view.Toast("复制报错日志失败，请重试")
					return
				}
				view.Toast("已复制报错日志")
			})
		}()
	}
	ui.Text("反馈").Style(s.FontSize(15), s.FontWeight(s.Semibold))
	ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.Radius(12)).Children(func() {
		ui.Button("").Label("报错日志").Style(flatControl(), s.Width(s.Fill), s.Height(46), s.Padding(0, 12),
			s.Align(s.Center), s.Gap(8)).Disabled(busy.Get).OnClick(copyLogs).Children(func() {
			ui.Text("报错日志").Style(s.Grow(1))
			ui.Icon(func() *ui.SVG { return chevronRightIcon }).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted))
		})
	})
}
