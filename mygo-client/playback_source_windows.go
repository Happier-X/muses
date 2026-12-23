package main

import (
	"context"
	"database/sql"
)

type playbackSourceResult struct {
	stream     *davStream
	Song       *song
	SourceType string
	Location   struct {
		Kind, Path, URL string
	}
}

// loadPlaybackSource 从曲库解析本地与 WebDAV 曲目。
func loadPlaybackSource(ctx context.Context, id string) (playbackSourceResult, error) {
	var row songRow
	var found bool
	if err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		var err error
		row, found, err = loadSongRow(ctx, tx, id)
		return err
	}); err == nil && found && !row.Missing && row.SourceType == "WEBDAV" {
		return webDavPlayback(ctx, row)
	} else if err == nil && found && !row.Missing && row.SourceType == "LOCAL" {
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
