package main

import "context"

func localFavoriteState(context.Context, string) (favoriteState, bool, error) {
	return favoriteState{}, false, nil
}
