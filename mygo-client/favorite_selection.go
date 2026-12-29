package main

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

const favoriteSelectionPath = "/library/favorite-selection"

type savedFavorite struct {
	ID, Title, Artist string
	Liked             bool
}

type favoriteSnapshot struct {
	Revision string
	Targets  []song
	Saved    []savedFavorite
}

// 只取固定喜欢的曲目身份。读完立即释放 SQLite 事务，不跨请求持锁。
func fixedFavorites(ctx context.Context) (favoriteIndex, error) {
	path, err := libraryPath(ctx)
	if err != nil {
		return favoriteIndex{}, err
	}
	return fixedFavoritesFile(ctx, path)
}

func fixedFavoritesFile(ctx context.Context, path string) (favoriteIndex, error) {
	index := newFavoriteIndex()
	err := withLibraryFile(ctx, path, false, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT id,title,coalesce(artist,'') FROM songs WHERE missing=0 AND sourceType<>'ONLINE'")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var track song
			if err := rows.Scan(&track.ID, &track.Title, &track.Artist); err != nil {
				return err
			}
			index.add(track)
		}
		return rows.Err()
	})
	return index, err
}

// 收藏列表只展示喜欢的有效引用，判断爱心则必须保留取消喜欢的记录及原始顺序。
func savedSelections(records []favoriteRecord) []savedFavorite {
	saved := make([]savedFavorite, 0, len(records))
	for _, r := range records {
		t := r.Track
		saved = append(saved, savedFavorite{ID: t.ID, Title: t.Title, Artist: t.Artist, Liked: r.Liked})
	}
	return saved
}

// 按位置合并两种命中，保留旧记录中最后一次操作的优先级。
type selectionIndex struct {
	saved       []savedFavorite
	ids, titles map[string][]int
}

func indexSelections(saved []savedFavorite) selectionIndex {
	index := selectionIndex{saved: saved, ids: map[string][]int{}, titles: map[string][]int{}}
	for pos, entry := range saved {
		index.ids[entry.ID] = append(index.ids[entry.ID], pos)
		if title := songIdentity(entry.Title); title != "" {
			index.titles[title] = append(index.titles[title], pos)
		}
	}
	return index
}

func (index selectionIndex) decision(fixed favoriteIndex, target song) (favoriteState, []int) {
	if fixed.contains(target) {
		return favoriteState{Fixed: true, Liked: true}, nil
	}
	replace := append([]int{}, index.ids[target.ID]...)
	for _, pos := range index.titles[songIdentity(target.Title)] {
		entry := index.saved[pos]
		if entry.ID != target.ID && sameArtists(entry.Artist, target.Artist) {
			replace = append(replace, pos)
		}
	}
	if len(replace) == 0 {
		return favoriteState{}, replace
	}
	slices.Sort(replace)
	return favoriteState{Liked: index.saved[replace[len(replace)-1]].Liked}, replace
}

func pageFavorites(ctx context.Context, pages []string) (map[string]bool, error) {
	snapshot, err := pageFavoriteSnapshot(ctx, pages)
	if err != nil {
		return nil, err
	}
	if snapshot.Targets == nil || snapshot.Saved == nil {
		return nil, errors.New("收藏快照不完整")
	}
	liked := make(map[string]bool)
	if len(snapshot.Targets) == 0 {
		return liked, nil
	}
	fixed, err := fixedFavorites(ctx)
	if err != nil {
		return nil, err
	}
	saved := indexSelections(snapshot.Saved)
	for _, target := range snapshot.Targets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		state, _ := saved.decision(fixed, target)
		if state.Liked {
			liked[target.ID] = true
		}
	}
	return liked, nil
}

func requestFavorite(ctx context.Context, id string, liked *bool) (favoriteState, error) {
	// 曲库中的本地与 WebDAV 歌曲固定喜欢，无需向在线会话查询。
	var fixedLocal bool
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM songs WHERE id=? AND missing=0 AND sourceType<>'ONLINE')", id).Scan(&fixedLocal)
	})
	if err != nil {
		return favoriteState{}, err
	}
	if fixedLocal {
		return favoriteState{Liked: true, Fixed: true}, nil
	}
	// 写入仍由宿主校验版本和目标曲目，不能使用展示时的旧快照。
	if liked == nil {
		if state, found, err := localFavoriteState(ctx, id); found || err != nil {
			return state, err
		}
	}
	for attempt := 0; attempt < 3; attempt++ {
		var snapshot favoriteSnapshot
		if err := call(ctx, favoriteSelectionPath, map[string]string{"songId": id}, &snapshot); err != nil {
			return favoriteState{}, err
		}
		if snapshot.Revision == "" || len(snapshot.Targets) != 1 || snapshot.Targets[0].ID != id || snapshot.Saved == nil {
			return favoriteState{}, errors.New("收藏快照不完整")
		}
		fixed, err := fixedFavorites(ctx)
		if err != nil {
			return favoriteState{}, err
		}
		state, replace := indexSelections(snapshot.Saved).decision(fixed, snapshot.Targets[0])
		if liked == nil || state.Fixed || state.Liked == *liked {
			return state, nil
		}
		body := map[string]any{"songId": id, "revision": snapshot.Revision, "liked": *liked, "replace": replace}
		var result struct{ Committed *bool }
		if err := call(ctx, favoriteSelectionPath, body, &result); err != nil {
			return favoriteState{}, err
		}
		if result.Committed == nil {
			return favoriteState{}, errors.New("没有收到收藏保存结果")
		}
		if *result.Committed {
			return favoriteState{Liked: *liked}, nil
		}
	}
	return favoriteState{}, errors.New("收藏已被其他操作更新，请重试")
}
