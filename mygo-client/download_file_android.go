package main

import (
	"context"

	"muses/mygo-client/internal/preferences"
)

func downloadPreferencesSnapshot(ctx context.Context, path string, keys ...string) (preferences.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return preferences.Load(path, append(keys, "download_queue_v1")...)
}
