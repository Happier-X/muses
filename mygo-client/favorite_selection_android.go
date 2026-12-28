package main

import "context"

func pageFavoriteSnapshot(ctx context.Context, pages []string) (favoriteSnapshot, error) {
	var snapshot favoriteSnapshot
	err := call(ctx, "/explore/favorite-candidates", map[string][]string{"pageIds": pages}, &snapshot)
	return snapshot, err
}

func localFavoriteState(context.Context, string) (favoriteState, bool, error) {
	return favoriteState{}, false, nil
}
