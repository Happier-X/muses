package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
)

func TestSearchFavoritesReuseAndRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first := song{ID: "online:a:1", Title: "春天", Artist: "甲"}
		second := song{ID: "online:b:2", Title: first.Title, Artist: first.Artist}
		local := song{ID: "online:b:3", Title: "夏天", Artist: "乙"}
		var reads atomic.Int32
		var groups *ui.Signal[[]searchPlatform]
		var liked func(song) bool
		v := &screen{}
		tt := ui.NewTester(func() {
			v.songs = ui.NewSignal(&library{})
			v.favoritesRevision = ui.NewSignal(0)
			groups = ui.NewSignalFunc([]searchPlatform(nil), nil)
			liked = v.searchLikedSongs(groups, func(context.Context) (*searchFavoriteIndex, error) {
				n := reads.Add(1)
				if n == 2 {
					return nil, errors.New("读取失败")
				}
				fixed := newFavoriteIndex()
				if n == 4 {
					fixed.add(song{ID: "local", Title: local.Title, Artist: local.Artist})
				}
				saved := indexSelections([]savedFavorite{{ID: first.ID, Title: first.Title, Artist: first.Artist, Liked: n == 1}})
				return &searchFavoriteIndex{fixed, saved}, nil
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
		v.songs.Set(&library{Songs: []song{local}})
		check(4, false, true)
		groups.Set(nil)
		check(4, false, false)
	})
}
