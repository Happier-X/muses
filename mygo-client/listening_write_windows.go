package main

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

func historyEntryFor(ctx context.Context, id string) (listeningEntry, error) {
	var row songRow
	var found bool
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		var err error
		row, found, err = loadSongRow(ctx, tx, id)
		return err
	})
	if err != nil {
		return listeningEntry{}, err
	}
	var track song
	var entry listeningEntry
	if found && !row.Missing {
		track = songFromRow(row)
		entry.CoverURI = nullText(row.CoverURI)
		if row.SourceType == "ONLINE" && validTrackReference(row.Path) {
			entry.OnlineTrack = &historyTrack{row.SourceID, row.Path, track.Artist, track.Album, track.DurationMs}
		}
	} else if strings.HasPrefix(id, "online:") {
		s := playbackSession{Queue: []string{id}, SongID: id}
		if err = s.captureOnline(ctx, playbackSession{}); err != nil {
			return entry, err
		}
		if len(s.OnlineSongs) == 0 {
			return entry, errors.New("在线曲目引用已失效")
		}
		online := s.OnlineSongs[0]
		track = online.track()
		entry.CoverURI = online.CoverURI
		entry.OnlineTrack = &historyTrack{online.SourceID, online.Path, online.Artist, online.Album, online.DurationMS}
	} else {
		return entry, errors.New("曲目不存在")
	}
	entry.SongID, entry.Title = track.ID, track.Title
	var parts []string
	for _, part := range []string{track.Artist, track.Album} {
		if strings.TrimSpace(part) != "" {
			parts = append(parts, part)
		}
	}
	entry.Subtitle = strings.Join(parts, " - ")
	return entry, nil
}
