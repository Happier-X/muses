package main

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
)

func TestFavoriteListCancelsSupersededAndHiddenReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := &screen{songs: ui.NewSignal(&library{}), favoritesRevision: ui.NewSignal(0),
			busy: ui.NewSignal(false), player: ui.NewSignalFunc(state{}, nil)}
		visible := ui.NewSignal(true)
		var reads, canceled atomic.Int32
		load := func(ctx context.Context) (library, error) {
			if reads.Add(1) == 2 {
				return library{Songs: []song{{ID: "new", Title: "最新收藏"}}}, nil
			}
			<-ctx.Done()
			canceled.Add(1)
			return library{Songs: []song{{ID: "old", Title: "过期收藏"}}}, nil
		}
		tt := ui.NewTester(func() {
			ui.Show(visible.Get, func() { v.favoriteList(ui.NewScrollState(), load) })
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		if _, ok := tt.Find("加载中…"); !ok {
			t.Fatal("首次读取未显示加载提示")
		}
		v.favoritesRevision.Set(1)
		tt.Frame()
		flushUI(tt)
		if _, ok := tt.Find("最新收藏"); !ok || canceled.Load() != 1 {
			t.Fatal("旧请求未取消或覆盖了新结果")
		}
		v.favoritesRevision.Set(2)
		tt.Frame()
		flushUI(tt)
		visible.Set(false)
		tt.Frame()
		flushUI(tt)
		v.favoritesRevision.Set(3)
		tt.Frame()
		flushUI(tt)
		if reads.Load() != 3 || canceled.Load() != 2 {
			t.Fatalf("离开页面后读取 %d 次，取消 %d 次", reads.Load(), canceled.Load())
		}
	})
}

func TestFavoriteListRefreshAndRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := &screen{songs: ui.NewSignal(&library{}), favoritesRevision: ui.NewSignal(0),
			busy: ui.NewSignal(false), player: ui.NewSignalFunc(state{}, nil)}
		scroll := ui.NewScrollState()
		var reads atomic.Int32
		release := make(chan struct{})
		load := func(ctx context.Context) (library, error) {
			n := reads.Add(1)
			if n == 2 {
				select {
				case <-ctx.Done():
					return library{}, ctx.Err()
				case <-release:
					return library{}, errors.New("读取失败")
				}
			}
			if n == 4 {
				return library{}, nil
			}
			var data library
			for i := range 60 {
				data.Songs = append(data.Songs, song{ID: fmt.Sprint(i), Title: fmt.Sprintf("歌曲%d", i)})
			}
			if n == 3 {
				data.Songs[12].Title = "新歌名"
			}
			return data, nil
		}
		tt := ui.NewTester(func() { v.favoriteList(scroll, load) }, 420, 640)
		defer checkAndCloseUI(t, tt)
		flushUI(tt)
		scroll.ScrollTo(0, 10*songRowHeight)
		tt.Frame()
		y := scroll.Y()
		check := func(title string) {
			t.Helper()
			if _, ok := tt.Find(title); !ok || y <= 0 || scroll.Y() != y {
				t.Fatalf("未保留 %s 或滚动位置变化 %.1f → %.1f", title, y, scroll.Y())
			}
			if _, ok := tt.Find("加载中…"); ok {
				t.Fatal("刷新不应显示首次加载提示")
			}
		}
		check("歌曲12")
		v.favoritesRevision.Set(1)
		tt.Frame()
		flushUI(tt)
		check("歌曲12")
		close(release)
		flushUI(tt)
		check("歌曲12")
		if err := tt.Click("重试"); err != nil {
			t.Fatal(err)
		}
		flushUI(tt)
		check("新歌名")
		v.songs.Set(&library{})
		tt.Frame()
		flushUI(tt)
		if _, ok := tt.Find("暂无喜欢的音乐"); !ok || reads.Load() != 4 {
			t.Fatal("曲库更新后没有展示空列表")
		}
	})
}
