package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
)

type onlineFavoriteIndex struct {
	fixed favoriteIndex
	saved selectionIndex
}

func readOnlineFavorites(ctx context.Context) (*onlineFavoriteIndex, error) {
	records, err := readFavoriteRecords(ctx)
	if err != nil {
		return nil, err
	}
	fixed, err := fixedFavorites(ctx)
	if err != nil {
		return nil, err
	}
	return &onlineFavoriteIndex{fixed, indexSelections(savedSelections(records))}, nil
}

func (index *onlineFavoriteIndex) liked(track song) bool {
	if index == nil {
		return false
	}
	state, _ := index.saved.decision(index.fixed, track)
	return state.Liked
}

// 搜索、排行榜和推荐行已有匹配所需的信息。切换结果只改变匹配目标，无需重新读取收藏。
func (v *screen) onlineLikedSongs(active func() bool, read func(context.Context) (*onlineFavoriteIndex, error)) func(song) bool {
	type key struct {
		active   bool
		songs    *library
		revision int
	}
	current := ui.NewSignal[*onlineFavoriteIndex](nil)
	result := ui.NewAsync(func() key {
		if !active() {
			return key{}
		}
		return key{true, v.songs.Get(), v.favoritesRevision.Get()}
	}, func(ctx context.Context, k key) (*onlineFavoriteIndex, error) {
		if !k.active {
			return nil, nil
		}
		request, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		return read(request)
	})
	ui.Watch(func() *onlineFavoriteIndex {
		if result.Err() != nil {
			return result.Peek()
		}
		return result.Get()
	}, func(index, _ *onlineFavoriteIndex) { current.Set(index) })
	return func(track song) bool {
		return current.Get().liked(track)
	}
}
