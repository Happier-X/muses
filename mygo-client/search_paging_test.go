package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSearchPagingBeforeSlowProviderFinishes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		providers := catalogPlatforms()[:2]
		params := onlineSearch{Keyword: "测试", Revision: 1}
		release := make(chan struct{})
		var groups *ui.Signal[[]searchPlatform]
		var paging *searchPaging
		lookup := func(ctx context.Context, req providerRequest) (providerPage, error) {
			if req.Platform == providers[0].ID {
				select {
				case <-release:
				case <-ctx.Done():
					return providerPage{}, ctx.Err()
				}
			}
			more := req.Page == 1
			id := req.Platform + "-1"
			if !more {
				id = req.Platform + "-2"
			}
			return providerPage{PageID: id, HasMore: &more, Songs: []catalogSong{{Platform: req.Platform, SongID: id}}}, nil
		}
		tt := ui.NewTester(func() {
			submitted := ui.NewSignal(params)
			groups = ui.NewSignalFunc(providers, nil)
			paging = newSearchPaging(groups, lookup)
			publish := searchProgressPublisher(submitted, groups)
			result := ui.NewAsync(submitted.Get, func(ctx context.Context, q onlineSearch) ([]searchPlatform, error) {
				return searchProviders(ctx, q.Keyword, providers, lookup, func(i int, item searchPlatform) {
					publish(ctx, q, i, item)
				})
			})
			ui.WatchFunc(result.Get, func(done, _ []searchPlatform) {
				groups.Set(mergeSearchPages(done, groups.Peek()))
			}, nil)
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		first := groups.Peek()
		if first[0].LoadedPage != 0 || first[1].LoadedPage != 1 || providers[1].LoadedPage != 0 {
			t.Fatal("快音源未提前展示或改动了原始目录")
		}
		paging.load(first[1])
		flushUI(tt)
		close(release)
		flushUI(tt)
		final := groups.Peek()
		if final[0].LoadedPage != 1 || final[1].LoadedPage != 2 || len(final[1].Results.Songs) != 2 {
			t.Fatal("慢音源完成后丢失已加载的分页", final)
		}
	})
}

func TestSearchPagingRejectsLateProgress(t *testing.T) {
	current := onlineSearch{Keyword: "同一个关键词", Revision: 2}
	providers := catalogPlatforms()
	var groups *ui.Signal[[]searchPlatform]
	tt := ui.NewTester(func() {
		groups = ui.NewSignalFunc(providers, nil)
		publish := searchProgressPublisher(ui.NewSignal(current), groups)
		old := current
		old.Revision--
		item := providers[0]
		item.Error = "旧请求"
		publish(t.Context(), old, 0, item)
		ctx, cancel := context.WithCancel(t.Context())
		publish(ctx, current, 0, item)
		cancel()
	}, 420, 640)
	defer checkAndCloseUI(t, tt)
	tt.Frame()
	if groups.Peek()[0].Error != "" {
		t.Fatal("已取消或上一轮搜索的进度覆盖了新请求")
	}
}

func TestSearchPagingIndependentRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		items := catalogPlatforms()[:2]
		for i := range items {
			items[i].term = "搜索"
			items[i].LoadedPage = 1
			items[i].Results = searchPage{PageID: items[i].ID, HasMore: true}
		}
		var paging *searchPaging
		var attempts atomic.Int32
		var slow context.Context
		release := make(chan struct{})
		builds := 0
		tt := ui.NewTester(func() {
			groups := ui.NewSignalFunc(items, nil)
			paging = newSearchPaging(groups, func(ctx context.Context, req providerRequest) (providerPage, error) {
				if req.Page != 2 || req.Keyword != "搜索" || req.AppendTo != req.Platform {
					t.Error("分页参数错误", req)
				}
				if req.Platform == items[1].ID {
					slow = ctx
					<-release
				} else if attempts.Add(1) == 1 {
					return providerPage{}, errors.New("暂时不可用")
				}
				return providerPage{PageID: "第二页"}, nil
			})
			v := &screen{}
			platform := ui.NewSignal("")
			filters := ui.NewScrollState()
			ui.List(func() []searchResultRow {
				builds++
				online := groupedSearchResults{platforms: groups.Get(), paging: paging}
				return v.combinedSearchRows(nil, librarySearchResult{}, false, online, searchQualityControls{}, filters, platform)
			}, func(row searchResultRow) string { return row.key }, func(row searchResultRow, _ ui.ListRow) {
				row.show()
			}).Style(s.Width(s.Fill), s.Height(s.Fill))
		}, 420, 760)
		defer checkAndCloseUI(t, tt)
		tt.Frame()
		initial := builds
		paging.load(items[1])
		paging.load(items[0])
		paging.load(items[0])
		flushUI(tt)
		if builds != initial || attempts.Load() != 1 || slow == nil {
			t.Error("分页开始或失败不应重建列表或重复请求", builds, attempts.Load())
		}
		if _, ok := tt.Find("暂时不可用"); !ok {
			t.Error("缺少分页错误提示")
		}
		if err := tt.Click("重试加载更多"); err != nil {
			t.Error(err)
		}
		flushUI(tt)
		if attempts.Load() != 2 || paging.groups.Peek()[0].LoadedPage != 2 || !paging.status[items[1].ID].Peek().loading {
			t.Error("重试应只更新对应音源")
		}
		paging.load(items[0])
		paging.reset()
		if slow == nil || slow.Err() != context.Canceled {
			t.Error("新搜索未取消之前的分页")
		}
		paging.groups.Set(nil)
		close(release)
		flushUI(tt)
		if len(paging.groups.Peek()) != 0 || attempts.Load() != 2 {
			t.Fatal("过期页面被重复加载或覆盖了新搜索")
		}
	})
}
