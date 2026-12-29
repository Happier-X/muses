package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
)

// 状态查询独立于后台任务。每次恢复可见时立即读取，上一轮返回后再计时。
func watchVisibleProgress[T any](ctx context.Context, interval, timeout time.Duration, active func() bool,
	read func(context.Context) (T, error), apply func(T, error)) {
	watchVisibleProgressFor(ctx, interval, timeout, active, func() struct{} { return struct{}{} },
		func(ctx context.Context, _ struct{}) (T, error) { return read(ctx) }, apply)
}

// 每轮在主线程准备查询参数，进度版本变化不会重置轮询间隔。
func watchVisibleProgressFor[K, T any](ctx context.Context, interval, timeout time.Duration, active func() bool,
	prepare func() K, read func(context.Context, K) (T, error), apply func(T, error)) {
	view := ui.Current()
	hidden := view.WindowHidden()
	ui.Watch(func() bool { return !hidden.Get() && active() }, func(active, _ bool) {
		if !active {
			return
		}
		session, cancel := context.WithCancel(ctx)
		cancelTimer := func() {}
		ui.OnCleanup(func() {
			cancel()
			cancelTimer()
		})
		var poll func()
		poll = func() {
			if session.Err() != nil {
				return
			}
			key := prepare()
			go func() {
				request, stop := context.WithTimeout(session, timeout)
				defer stop()
				data, err := read(request, key)
				view.Post(func() {
					if session.Err() != nil {
						return
					}
					cancelTimer = view.After(interval, poll)
					apply(data, err)
				})
			}()
		}
		poll()
	})
}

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
