package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
)

// 页面保留上次成功的快照。隐藏窗口或手动刷新时，释放旧订阅和重试定时器。
func listeningFeed[T any](timeout time.Duration, read func(context.Context, string) (string, T, error),
	onSuccess func(), apply func(T)) (*ui.Signal[bool], *ui.Signal[string], func()) {
	view := ui.Current()
	hidden := view.WindowHidden()
	refreshing := ui.NewSignal(true)
	status := ui.NewSignal("")
	manual := ui.NewSignal(0)
	ui.Watch(func() int {
		if hidden.Get() {
			return -1
		}
		return manual.Get()
	}, func(session, _ int) {
		if session < 0 {
			return
		}
		type request struct {
			after    string
			sequence int
		}
		type response struct {
			key      request
			revision string
			data     T
			err      string
		}
		key := ui.NewSignal(request{})
		result := ui.NewAsync(key.Get, func(ctx context.Context, k request) (*response, error) {
			limit := timeout
			if k.after != "" {
				limit = 30 * time.Second
			}
			ctx, cancel := context.WithTimeout(ctx, limit)
			defer cancel()
			revision, data, err := read(ctx, k.after)
			return &response{k, revision, data, message(err)}, nil
		})
		ui.Watch(result.Get, func(r, _ *response) {
			refreshing.Set(false)
			status.Set(r.err)
			if r.err != "" {
				if r.key.after != "" {
					ui.OnCleanup(view.After(3*time.Second, func() {
						key.Set(request{r.key.after, r.key.sequence + 1})
					}))
				}
				return
			}
			// 日历等依赖本地时间的内容在版本不变时也可能需要更新。
			if onSuccess != nil {
				onSuccess()
			}
			if r.key.after == "" || r.revision != r.key.after {
				apply(r.data)
			}
			if r.revision != "" {
				key.Set(request{r.revision, r.key.sequence + 1})
			}
		})
	})
	return refreshing, status, func() {
		if refreshing.Peek() {
			return
		}
		refreshing.Set(true)
		status.Set("")
		manual.Set(manual.Peek() + 1)
	}
}
