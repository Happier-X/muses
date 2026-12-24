package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

var scanExtensions = []string{"aac", "aiff", "alac", "ape", "flac", "m4a", "m4b", "mp3", "ogg", "opus", "wav", "wma"}

func supportedAudio(path string) bool {
	return slices.Contains(scanExtensions, strings.ToLower(strings.TrimPrefix(filepath.Ext(path), ".")))
}

const songTagsVersion = 1

type localSourceRow struct {
	id, name, path string
}

func localSourceRows(ctx context.Context, tx *sql.Tx) ([]localSourceRow, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,name,coalesce(path,'') FROM sources WHERE type='LOCAL' ORDER BY createdAt")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []localSourceRow
	for rows.Next() {
		var row localSourceRow
		if err := rows.Scan(&row.id, &row.name, &row.path); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func sourceExists(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sources WHERE id=?", id).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

func formatUUID(b []byte) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func randomLocalSourceID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return formatUUID(raw[:]), nil
}

func stableSongID(sourceID, file string) string {
	sum := sha256.Sum256([]byte(sourceID + "|" + file))
	return fmt.Sprintf("%x", sum)
}

func nullText(value sql.NullString) string {
	if value.Valid {
		return value.String
	}
	return ""
}

type songRow struct {
	ID, SourceID, SourceType, Path, Title string
	Artist, AlbumTitle                    sql.NullString
	DurationMs, DurationSec               int64
	CoverURI, Lyrics, LyricsFormat        sql.NullString
	LyricsSource                          sql.NullString
	MetaTitle, MetaArtist                 sql.NullString
	MetaAlbum, MetaCover                  sql.NullString
	TagsVersion                           int
	Missing                               bool
	AudioQuality                          sql.NullString
}

func loadSourceRows(ctx context.Context, tx *sql.Tx, sourceID string) ([]songRow, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+songRowColumns+" FROM songs WHERE sourceId=?", sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []songRow
	for rows.Next() {
		row, err := scanSongRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

const songRowColumns = `id,sourceId,sourceType,path,title,artist,albumTitle,durationMs,durationSec,
 coverUri,lyrics,lyricsFormat,lyricsSource,metaTitle,metaArtist,metaAlbum,metaCover,tagsVersion,missing,audioQuality`

func scanSongRow(scan func(...any) error) (songRow, error) {
	var row songRow
	var missing int
	err := scan(&row.ID, &row.SourceID, &row.SourceType, &row.Path, &row.Title, &row.Artist,
		&row.AlbumTitle, &row.DurationMs, &row.DurationSec, &row.CoverURI, &row.Lyrics, &row.LyricsFormat,
		&row.LyricsSource, &row.MetaTitle, &row.MetaArtist, &row.MetaAlbum, &row.MetaCover,
		&row.TagsVersion, &missing, &row.AudioQuality)
	row.Missing = missing != 0
	return row, err
}

func loadSongRow(ctx context.Context, tx *sql.Tx, id string) (songRow, bool, error) {
	row, err := scanSongRow(tx.QueryRowContext(ctx, "SELECT "+songRowColumns+" FROM songs WHERE id=?", id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return songRow{}, false, nil
	}
	if err != nil {
		return songRow{}, false, err
	}
	return row, true, nil
}

func optionalText(value string) sql.NullString {
	if strings.TrimSpace(value) == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: value, Valid: true}
}

func mergeScannedSong(old, scanned songRow) songRow {
	if scanned.TagsVersion >= songTagsVersion {
		out := scanned
		if out.DurationMs == 0 {
			out.DurationMs = old.DurationMs
		}
		if out.DurationSec == 0 {
			out.DurationSec = old.DurationSec
		}
		out.Missing = false
		return out
	}
	out := old
	if strings.TrimSpace(scanned.Path) != "" {
		out.Path = scanned.Path
	}
	if old.TagsVersion < songTagsVersion && !old.MetaTitle.Valid && strings.TrimSpace(scanned.Title) != "" {
		out.Title = scanned.Title
	}
	if !out.Artist.Valid {
		out.Artist = scanned.Artist
	}
	if !out.AlbumTitle.Valid {
		out.AlbumTitle = scanned.AlbumTitle
	}
	if out.DurationMs <= 0 {
		out.DurationMs = scanned.DurationMs
	}
	if out.DurationSec <= 0 {
		out.DurationSec = scanned.DurationSec
	}
	if !old.MetaCover.Valid && !out.CoverURI.Valid {
		out.CoverURI = scanned.CoverURI
	}
	if !old.LyricsSource.Valid && !out.Lyrics.Valid {
		out.Lyrics = scanned.Lyrics
	}
	if !out.LyricsFormat.Valid {
		out.LyricsFormat = scanned.LyricsFormat
	}
	if !out.LyricsSource.Valid {
		out.LyricsSource = scanned.LyricsSource
	}
	if !out.MetaTitle.Valid {
		out.MetaTitle = scanned.MetaTitle
	}
	if !out.MetaArtist.Valid {
		out.MetaArtist = scanned.MetaArtist
	}
	if !out.MetaAlbum.Valid {
		out.MetaAlbum = scanned.MetaAlbum
	}
	if !out.MetaCover.Valid {
		out.MetaCover = scanned.MetaCover
	}
	if scanned.TagsVersion > out.TagsVersion {
		out.TagsVersion = scanned.TagsVersion
	}
	out.Missing = false
	if scanned.AudioQuality.Valid {
		out.AudioQuality = scanned.AudioQuality
	}
	return out
}

func upsertSong(ctx context.Context, tx *sql.Tx, row songRow) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO songs
 (id,sourceId,sourceType,path,title,artist,albumTitle,durationMs,durationSec,coverUri,lyrics,lyricsFormat,lyricsSource,metaTitle,metaArtist,metaAlbum,metaCover,tagsVersion,missing,audioQuality)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET sourceId=excluded.sourceId,sourceType=excluded.sourceType,path=excluded.path,
 title=excluded.title,artist=excluded.artist,albumTitle=excluded.albumTitle,durationMs=excluded.durationMs,
 durationSec=excluded.durationSec,coverUri=excluded.coverUri,lyrics=excluded.lyrics,lyricsFormat=excluded.lyricsFormat,
 lyricsSource=excluded.lyricsSource,metaTitle=excluded.metaTitle,metaArtist=excluded.metaArtist,metaAlbum=excluded.metaAlbum,
 metaCover=excluded.metaCover,tagsVersion=excluded.tagsVersion,missing=excluded.missing,audioQuality=excluded.audioQuality`,
		row.ID, row.SourceID, row.SourceType, row.Path, row.Title, nullableString(row.Artist), nullableString(row.AlbumTitle),
		row.DurationMs, row.DurationSec, nullableString(row.CoverURI), nullableString(row.Lyrics), nullableString(row.LyricsFormat),
		nullableString(row.LyricsSource), nullableString(row.MetaTitle), nullableString(row.MetaArtist),
		nullableString(row.MetaAlbum), nullableString(row.MetaCover), row.TagsVersion, boolInt(row.Missing),
		nullableString(row.AudioQuality))
	return err
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func shouldSkipScan(scanned, existingVisible int) bool {
	if existingVisible <= 0 {
		return false
	}
	if scanned == 0 {
		return true
	}
	return existingVisible >= 10 && scanned*2 < existingVisible
}

// 在同一个写事务中合并、标记缺失并更新索引，本地和 WebDAV 音源共用。
func reconcileSource(ctx context.Context, tx *sql.Tx, id string, existing, entities []songRow, result *sourceScanResult) error {
	oldByID := make(map[string]*songRow, len(existing))
	for i := range existing {
		oldByID[existing[i].ID] = &existing[i]
	}
	if _, err := tx.ExecContext(ctx, "UPDATE songs SET missing=1 WHERE sourceId=?", id); err != nil {
		return err
	}
	scannedIDs := make(map[string]bool, len(entities))
	added := 0
	for _, entity := range entities {
		scannedIDs[entity.ID] = true
		if old := oldByID[entity.ID]; old != nil {
			entity = mergeScannedSong(*old, entity)
		} else {
			added++
		}
		if err := upsertSong(ctx, tx, entity); err != nil {
			return err
		}
	}
	if err := rebuildDerivedIndexes(ctx, tx); err != nil {
		return err
	}
	missing := 0
	for _, old := range existing {
		if !scannedIDs[old.ID] {
			missing++
		}
	}
	*result = sourceScanResult{Scanned: len(entities), Added: added, Missing: missing}
	return nil
}
