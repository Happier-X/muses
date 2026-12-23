package main

import (
	"context"
	"muses/mygo-client/internal/preferences"
)

func listeningWatchPath(legacy string) string { return legacy }
func readListening(_ context.Context, path string, keys ...string) (preferences.Snapshot, error) {
	return preferences.Load(path, keys...)
}
