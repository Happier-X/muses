package main

import (
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
)

// repeatWhileVisible 在窗口可见时按间隔执行 run。窗口隐藏后取消下一次
// 计时，再次显示时重新开始；计时器与监听都随当前界面一起释放。
func repeatWhileVisible(view *ui.Context, interval time.Duration, run func()) {
	hidden := view.WindowHidden()
	stopTimer := func() {}
	stopped := false
	var schedule func()
	schedule = func() {
		if stopped || hidden.Peek() {
			return
		}
		stopTimer = view.After(interval, func() {
			if stopped {
				return
			}
			run()
			if !stopped {
				schedule()
			}
		})
	}
	ui.OnCleanup(func() {
		stopped = true
		stopTimer()
	})
	ui.Watch(hidden.Get, func(isHidden, _ bool) {
		stopTimer()
		if !stopped && !isHidden {
			schedule()
		}
	})
}

// windowHidden 把窗口可见性转成可供后台协程读取的原子标志。
// 必须在界面构建期间调用，监听随当前界面释放。
func windowHidden(view *ui.Context) *atomic.Bool {
	hidden := view.WindowHidden()
	flag := &atomic.Bool{}
	flag.Store(hidden.Peek())
	ui.Watch(hidden.Get, func(isHidden, _ bool) {
		flag.Store(isHidden)
	})
	return flag
}
