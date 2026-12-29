package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
)

func TestSearchFavoritesDisplayMatchesDecision(t *testing.T) {
	records := []savedFavorite{
		{ID: "a", Title: "旧标题", Liked: true},
		{ID: "b", Title: "回声", Artist: "甲（Artist）／乙", Liked: false},
		{ID: "c", Title: "回声", Artist: "丙", Liked: true},
		{ID: "d", Title: "回声", Artist: "乙 feat. Artist", Liked: true},
		{ID: "a", Title: "新标题", Liked: false},
	}
	targets := []song{
		{ID: "a", Title: "回声", Artist: "乙、甲"},
		{ID: "b", Title: "回声", Artist: "甲 / 乙"},
		{ID: "c", Title: "回声", Artist: "丙"},
		{ID: "e", Title: "回声", Artist: "乙 feat. Artist"},
		{ID: "f", Title: "回声", Artist: "丁"},
		{ID: "a"},
	}
	for n := 0; n <= len(records); n++ {
		index := indexSelections(records[:n])
		for _, target := range targets {
			state, _ := index.decision(favoriteIndex{}, target)
			if index.liked(target) != state.Liked {
				t.Fatalf("前 %d 条记录中歌曲 %s 的展示和保存判断不一致", n, target.ID)
			}
		}
	}
}

func TestSearchFavoritesPageReplacement(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first, next := song{ID: "online:1"}, song{ID: "online:2"}
		var page *ui.Signal[searchPage]
		var reads atomic.Int32
		var liked func(song) bool
		cancelled, release := make(chan struct{}), make(chan struct{})
		tt := ui.NewTester(func() {
			v := &screen{songs: ui.NewSignal(&library{}), favoritesRevision: ui.NewSignal(0)}
			page = ui.NewSignalFunc(searchPage{PageID: "a", Songs: []song{first}}, nil)
			liked = v.onlineLikedSongs(func() bool { return len(page.Get().Songs) > 0 }, func(ctx context.Context, _ *favoriteIndex) (*onlineFavoriteIndex, error) {
				id := next.ID
				if reads.Add(1) == 1 {
					<-ctx.Done()
					close(cancelled)
					<-release
					id = first.ID
				}
				return &onlineFavoriteIndex{fixed: &favoriteIndex{}, saved: indexSelections([]savedFavorite{{ID: id, Liked: true}})}, nil
			})
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		flushUI(tt)
		page.Set(searchPage{})
		tt.Frame()
		flushUI(tt)
		select {
		case <-cancelled:
		default:
			t.Fatal("页面清空后未取消旧读取")
		}
		page.Set(searchPage{PageID: "b", Songs: []song{next}})
		tt.Frame()
		flushUI(tt)
		unblock()
		flushUI(tt)
		page.Set(searchPage{PageID: "c", Songs: []song{next, first}})
		tt.Frame()
		flushUI(tt)
		if reads.Load() != 2 || liked(first) || !liked(next) {
			t.Fatal("迟到的索引覆盖了新页面，或更换页面重复读取")
		}
	})
}

func TestSearchFavoritesReuseAndRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first := song{ID: "online:a:1", Title: "春天", Artist: "甲"}
		second := song{ID: "online:b:2", Title: first.Title, Artist: first.Artist}
		local := song{ID: "online:b:3", Title: "夏天", Artist: "乙"}
		var reads, scans atomic.Int32
		var groups *ui.Signal[[]searchPlatform]
		var liked func(song) bool
		v := &screen{}
		tt := ui.NewTester(func() {
			v.songs = ui.NewSignal(&library{})
			v.favoritesRevision = ui.NewSignal(0)
			groups = ui.NewSignalFunc([]searchPlatform(nil), nil)
			liked = v.onlineLikedSongs(func() bool { return hasSearchSongs(groups.Get()) }, func(_ context.Context, fixed *favoriteIndex) (*onlineFavoriteIndex, error) {
				n := reads.Add(1)
				if fixed == nil {
					scans.Add(1)
					localIndex := newFavoriteIndex()
					fixed = &localIndex
					if n == 4 {
						fixed.add(song{ID: "local", Title: local.Title, Artist: local.Artist})
					}
				}
				if n == 2 {
					return nil, errors.New("读取失败")
				}
				saved := indexSelections([]savedFavorite{{ID: first.ID, Title: first.Title, Artist: first.Artist, Liked: n == 1}})
				return &onlineFavoriteIndex{fixed: fixed, saved: saved}, nil
			})
		}, 420, 640)
		defer checkAndCloseUI(t, tt)
		check := func(want int32, online, inLibrary bool) {
			t.Helper()
			tt.Frame()
			flushUI(tt)
			if reads.Load() != want || liked(first) != online || liked(second) != online || liked(local) != inLibrary {
				t.Fatalf("读取次数 %d，收藏状态 %v %v %v", reads.Load(), liked(first), liked(second), liked(local))
			}
		}
		check(0, false, false)
		a := searchPlatform{Results: searchPage{PageID: "a", Songs: []song{first}}}
		groups.Set([]searchPlatform{a})
		check(1, true, false)
		b := searchPlatform{Results: searchPage{PageID: "b", Songs: []song{second}}}
		groups.Set([]searchPlatform{a, b})
		check(1, true, false)
		b.Results = searchPage{PageID: "b2", Songs: []song{second, local}}
		groups.Set([]searchPlatform{a, b})
		check(1, true, false)
		v.favoritesRevision.Set(1)
		check(2, true, false)
		v.favoritesRevision.Set(2)
		check(3, false, false)
		if scans.Load() != 1 {
			t.Fatalf("收藏刷新导致曲库重复扫描，共 %d 次", scans.Load())
		}
		v.songs.Set(&library{Songs: []song{local}})
		check(4, false, true)
		if scans.Load() != 2 {
			t.Fatalf("更新曲库后扫描次数 %d", scans.Load())
		}
		groups.Set(nil)
		check(4, false, false)
	})
}
