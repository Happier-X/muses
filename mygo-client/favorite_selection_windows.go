package main

import (
	"context"
	"strings"
)

// 收藏列表只展示喜欢的有效引用，判断爱心则必须保留取消喜欢的记录及原始顺序。
func savedSelections(records []favoriteRecord) []savedFavorite {
	saved := make([]savedFavorite, 0, len(records))
	for _, r := range records {
		t := r.Track
		saved = append(saved, savedFavorite{ID: t.ID, Title: t.Title, Artist: t.Artist, Liked: r.Liked})
	}
	return saved
}

func pageFavoriteSnapshot(ctx context.Context, pages []string) (favoriteSnapshot, error) {
	tracks := currentCatalog.selectTracks(pages, nil)
	snapshot := favoriteSnapshot{Targets: make([]song, 0, len(tracks)), Saved: []savedFavorite{}}
	for _, track := range tracks {
		snapshot.Targets = append(snapshot.Targets, track.track())
	}
	if len(tracks) == 0 {
		return snapshot, ctx.Err()
	}
	records, err := readFavoriteRecords(ctx)
	if err != nil {
		return favoriteSnapshot{}, err
	}
	snapshot.Saved = savedSelections(records)
	return snapshot, nil
}

func localFavoriteState(ctx context.Context, id string) (favoriteState, bool, error) {
	if !strings.HasPrefix(id, "online:") {
		return favoriteState{}, false, nil
	}
	records, err := readFavoriteRecords(ctx)
	if err != nil {
		return favoriteState{}, false, err
	}
	var target song
	if restored := restoredTracks.lookup([]string{id}); len(restored) > 0 {
		target = restored[0].track()
	} else {
		for i := len(records) - 1; i >= 0; i-- {
			t := records[i].Track
			if t.ID == id && validTrackReference(t.Reference) {
				target = song{ID: id, Title: t.Title, Artist: t.Artist}
				break
			}
		}
		if target.ID == "" {
			if tracks := currentCatalog.selectTracks(nil, []string{id}); len(tracks) > 0 {
				target = tracks[0].track()
			}
		}
	}
	if target.ID == "" {
		return favoriteState{}, false, nil
	}
	fixed, err := fixedFavorites(ctx)
	if err != nil {
		return favoriteState{}, false, err
	}
	state, _ := indexSelections(savedSelections(records)).decision(fixed, target)
	return state, true, nil
}

// 旧握手失效时，如果页面和收藏足以还原整个队列，仍允许查看。
func completeQueueTracks(ctx context.Context, ids []string, found map[string]song, sessionErr error) error {
	wanted := make(map[string]bool)
	for _, id := range ids {
		if _, ok := found[id]; !ok {
			wanted[id] = true
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	tracks, err := onlineFavorites(ctx)
	if err != nil {
		return err
	}
	for _, track := range tracks {
		if wanted[track.ID] {
			found[track.ID] = track
			delete(wanted, track.ID)
		}
	}
	if len(wanted) > 0 {
		return sessionErr
	}
	return nil
}
