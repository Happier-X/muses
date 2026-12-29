package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
)

type onlineFavoriteIndex struct {
	songs *library
	fixed *favoriteIndex
	saved selectionIndex
}

func readOnlineFavorites(ctx context.Context, fixed *favoriteIndex) (*onlineFavoriteIndex, error) {
	records, err := readFavoriteRecords(ctx)
	if err != nil {
		return nil, err
	}
	if fixed == nil {
		local, err := fixedFavorites(ctx)
		if err != nil {
			return nil, err
		}
		fixed = &local
	}
	return &onlineFavoriteIndex{fixed: fixed, saved: indexSelections(savedSelections(records))}, nil
}

func (index *onlineFavoriteIndex) liked(track song) bool {
	if index == nil {
		return false
	}
	return index.fixed.contains(track) || index.saved.liked(track)
}

// 搜索、排行榜和推荐行已有匹配所需的信息。切换结果只改变匹配目标，无需重新读取收藏。
func (v *screen) onlineLikedSongs(active func() bool, read func(context.Context, *favoriteIndex) (*onlineFavoriteIndex, error)) func(song) bool {
	type key struct {
		active   bool
		songs    *library
		revision int
	}
	type request struct {
		key
		fixed *favoriteIndex
	}
	current := ui.NewSignal[*onlineFavoriteIndex](nil)
	result := ui.NewAsyncFunc(func() request {
		if !active() {
			return request{}
		}
		k := request{key: key{true, v.songs.Get(), v.favoritesRevision.Get()}}
		// 只复用同一份已加载曲库的只读索引。缓存本身不触发刷新。
		if prev := current.Peek(); prev != nil && k.songs != nil && prev.songs == k.songs {
			k.fixed = prev.fixed
		}
		return k
	}, func(ctx context.Context, k request) (*onlineFavoriteIndex, error) {
		if !k.active {
			return nil, nil
		}
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		index, err := read(ctx, k.fixed)
		if err != nil {
			return nil, err
		}
		index.songs = k.songs
		return index, nil
	}, func(a, b request) bool { return a.key == b.key })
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
