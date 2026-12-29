package main

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
)

type downloadFeed struct {
	model      *ui.Signal[*downloadListModel]
	refreshing *ui.Signal[bool]
	loadError  *ui.Signal[string]
	refresh    func()
}

// 页面只拥有队列读取和下一次轮询，实际传输由下载调度器管理。
func newDownloadFeed(busy func() bool, load func(context.Context) (downloadQueue, error)) downloadFeed {
	view := ui.Current()
	feed := downloadFeed{
		model:      ui.NewSignal[*downloadListModel](nil),
		refreshing: ui.NewSignal(false),
		loadError:  ui.NewSignal(""),
	}
	type readResult struct {
		model *downloadListModel
		err   string
		delay time.Duration
	}
	// 可见性变化由 MyGo 取消上一次读取并丢弃迟到的结果。
	hidden := view.WindowHidden()
	// 后台只读取已由界面确认的不可变快照，不访问界面信号。
	var applied atomic.Pointer[downloadListModel]
	result := ui.NewAsync(hidden.Get, func(ctx context.Context, paused bool) (readResult, error) {
		if paused {
			return readResult{}, nil
		}
		request, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		q, err := load(request)
		r := readResult{delay: q.pollDelay(err != nil)}
		if err == nil {
			r.model = applied.Load().next(q)
		} else {
			r.err = message(err)
		}
		return r, nil
	})
	cancelPoll := func() {}
	var schedulePoll func(time.Duration)
	schedulePoll = func(delay time.Duration) {
		if hidden.Peek() {
			return
		}
		cancelPoll = view.After(delay, func() {
			if hidden.Peek() {
				return
			}
			if busy() || feed.refreshing.Peek() {
				schedulePoll(delay)
				return
			}
			ui.Refresh(result)
		})
	}
	ui.OnCleanup(func() { cancelPoll() })
	ui.Watch(hidden.Get, func(isHidden, _ bool) {
		if isHidden {
			cancelPoll()
			feed.refreshing.Set(false)
		}
	})
	ui.WatchFunc(result.Get, func(r, _ readResult) {
		if hidden.Peek() || r.delay == 0 {
			return
		}
		cancelPoll()
		feed.loadError.Set(r.err)
		if r.model != nil {
			applied.Store(r.model)
			feed.model.Set(r.model)
		}
		feed.refreshing.Set(false)
		schedulePoll(r.delay)
	}, nil)
	feed.refresh = func() {
		if hidden.Peek() || busy() {
			feed.refreshing.Set(false)
			return
		}
		cancelPoll()
		feed.refreshing.Set(true)
		ui.Refresh(result)
	}
	return feed
}
