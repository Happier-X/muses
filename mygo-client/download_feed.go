package main

import (
	"context"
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
	result := ui.NewAsync(nil, func(ctx context.Context, _ struct{}) (readResult, error) {
		request, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		q, err := load(request)
		r := readResult{delay: q.pollDelay(err != nil)}
		if err == nil {
			r.model = makeDownloadList(q)
		} else {
			r.err = message(err)
		}
		return r, nil
	})
	hidden := view.WindowHidden()
	cancelPoll := func() {}
	var pollDelay time.Duration
	hasResult := false
	var schedulePoll func()
	schedulePoll = func() {
		if hidden.Peek() {
			return
		}
		cancelPoll = view.After(pollDelay, func() {
			if busy() || feed.refreshing.Peek() {
				schedulePoll()
				return
			}
			ui.Refresh(result)
		})
	}
	ui.OnCleanup(func() { cancelPoll() })
	ui.Watch(hidden.Get, func(isHidden, _ bool) {
		cancelPoll()
		if !isHidden && hasResult {
			schedulePoll()
		}
	})
	ui.WatchFunc(result.Get, func(r, _ readResult) {
		cancelPoll()
		pollDelay, hasResult = r.delay, true
		feed.loadError.Set(r.err)
		if r.model != nil {
			feed.model.Set(r.model)
		}
		feed.refreshing.Set(false)
		schedulePoll()
	}, nil)
	feed.refresh = func() {
		if busy() {
			feed.refreshing.Set(false)
			return
		}
		cancelPoll()
		feed.refreshing.Set(true)
		ui.Refresh(result)
	}
	return feed
}
