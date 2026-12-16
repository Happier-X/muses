package main

import (
	"context"

	"github.com/egoist/mygo"
)

func pickDownloadDirectory(ctx context.Context, _ downloadPreferences) (downloadPreferences, error) {
	var result downloadPreferences
	err := updateDownloadPreferences(ctx, "pickDirectory", "", &result)
	return result, err
}

func scanLocalMusic(ctx context.Context, pickFolder bool, onScanning func()) (string, error) {
	path := "/library/scan-local"
	if pickFolder {
		path = "/library/import-local"
	} else {
		onScanning()
	}
	return requestLocalScan(ctx, path, map[string]string{})
}

func pickLocalMusicDirectory(ctx context.Context) (string, error) {
	var result struct{ Path string }
	err := call(ctx, "/sources/pick-local-directory", nil, &result)
	return result.Path, err
}

func media(ctx context.Context, path, id string, out any) error {
	return call(ctx, path, map[string]string{"songId": id}, out)
}

func collectionSongs(ctx context.Context, field, id string, out *library) error {
	return call(ctx, "/library/songs", map[string]string{field: id}, out)
}

func call(ctx context.Context, path string, body, out any) error {
	if body == nil {
		body = struct{}{}
	}
	return mygo.Native("muses").Call(ctx, path, body, out)
}
