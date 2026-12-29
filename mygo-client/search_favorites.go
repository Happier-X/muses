package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
)

type searchFavoriteIndex struct {
	fixed favoriteIndex
	saved selectionIndex
}

func readSearchFavorites(ctx context.Context) (*searchFavoriteIndex, error) {
	records, err := readFavoriteRecords(ctx)
	if err != nil {
		return nil, err
	}
	fixed, err := fixedFavorites(ctx)
	if err != nil {
		return nil, err
	}
	return &searchFavoriteIndex{fixed, indexSelections(savedSelections(records))}, nil
}

// 搜索行已经包含匹配收藏所需的歌曲信息。新音源和翻页只增加匹配目标，索引仍可复用。
func (v *screen) searchLikedSongs(groups *ui.Signal[[]searchPlatform], read func(context.Context) (*searchFavoriteIndex, error)) func(song) bool {
	type key struct {
		active   bool
		songs    *library
		revision int
	}
	current := ui.NewSignal[*searchFavoriteIndex](nil)
	result := ui.NewAsync(func() key {
		for _, group := range groups.Get() {
			if len(group.Results.Songs) > 0 {
				return key{true, v.songs.Get(), v.favoritesRevision.Get()}
			}
		}
		return key{}
	}, func(ctx context.Context, k key) (*searchFavoriteIndex, error) {
		if !k.active {
			return nil, nil
		}
		request, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		return read(request)
	})
	ui.Watch(func() *searchFavoriteIndex {
		if result.Err() != nil {
			return result.Peek()
		}
		return result.Get()
	}, func(index, _ *searchFavoriteIndex) { current.Set(index) })
	return func(track song) bool {
		index := current.Get()
		if index == nil {
			return false
		}
		state, _ := index.saved.decision(index.fixed, track)
		return state.Liked
	}
}
