package main

import (
	"context"
	"database/sql"
)

type playbackSourceResult struct {
	Song       *song
	SourceType string
	Location   struct {
		Kind, Path, URL string
	}
}

// loadPlaybackSource 本地曲目直接读取 Room；其它类型仍交给原服务解析。
func loadPlaybackSource(ctx context.Context, id string) (playbackSourceResult, error) {
	var row songRow
	var found bool
	if err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		var err error
		row, found, err = loadSongRow(ctx, tx, id)
		return err
	}); err == nil && found && !row.Missing && row.SourceType == "LOCAL" {
		track := songFromRow(row)
		item := playbackSourceResult{Song: &track, SourceType: "LOCAL"}
		item.Location.Kind = "file"
		item.Location.Path = row.Path
		return item, nil
	}
	var item playbackSourceResult
	if err := call(ctx, "/library/playback-source", map[string]string{"songId": id}, &item); err != nil {
		return playbackSourceResult{}, err
	}
	return item, nil
}
