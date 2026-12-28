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
	cancelPoll := func() {}
	ui.OnCleanup(func() { cancelPoll() })
	ui.WatchFunc(result.Get, func(r, _ readResult) {
		cancelPoll()
		feed.loadError.Set(r.err)
		if r.model != nil {
			feed.model.Set(r.model)
		}
		feed.refreshing.Set(false)
		cancelPoll = view.After(r.delay, func() {
			if !busy() && !feed.refreshing.Peek() {
				ui.Refresh(result)
			}
		})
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
