package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// repeatWhileVisible 在窗口可见时按间隔执行 run。窗口隐藏后取消下一次
// 计时，再次显示时重新开始；计时器与监听都随当前界面一起释放。
func repeatWhileVisible(interval time.Duration, run func()) {
	view := ui.Current()
	ui.Watch(view.WindowHidden().Get, func(hidden, _ bool) {
		if hidden {
			return
		}
		var tick, cancel func()
		tick = func() {
			// 先登记下一次，run 中即使关闭页面也能由当前监听清理。
			cancel = view.After(interval, tick)
			run()
		}
		cancel = view.After(interval, tick)
		ui.OnCleanup(func() { cancel() })
	})
}
