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

// 扫描只需匹配旧编号和路径，不把全库歌词及人工修订载入内存。
type scanReference struct {
	ID, Path string
	Missing  bool
}

func loadSourceRows(ctx context.Context, tx *sql.Tx, sourceID string) ([]scanReference, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,path,missing FROM songs WHERE sourceId=?", sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []scanReference
	var row scanReference
	for rows.Next() {
		if err := rows.Scan(&row.ID, &row.Path, &row.Missing); err != nil {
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

func (row *songRow) hasScanTags() bool {
	return row.TagsVersion != 0 || row.CoverURI.Valid || row.AudioQuality.Valid ||
		row.Lyrics.Valid || row.LyricsFormat.Valid || row.LyricsSource.Valid ||
		row.MetaTitle.Valid || row.MetaArtist.Valid || row.MetaAlbum.Valid || row.MetaCover.Valid
}

// 系统媒体列表和远程目录不含完整标签。与 mergeScannedSong 一致，
// 只补空字段，保留已读标签、人工标题、封面和歌词。用同组参数判断变化，
// 让 SQLite 直接跳过无需更新的行，避免搬动包含大段歌词的记录。
const refreshScannedSong = `UPDATE songs SET missing=0,
 path=coalesce(?1,path),
 title=CASE WHEN tagsVersion<?2 AND metaTitle IS NULL THEN coalesce(?3,title) ELSE title END,
 artist=coalesce(artist,?4),albumTitle=coalesce(albumTitle,?5),
 durationMs=CASE WHEN durationMs<=0 THEN ?6 ELSE durationMs END,
 durationSec=CASE WHEN durationSec<=0 THEN ?7 ELSE durationSec END
 WHERE id=?8 AND sourceId=?9 AND (
 missing<>0 OR (?1 IS NOT NULL AND path IS NOT ?1)
 OR (tagsVersion<?2 AND metaTitle IS NULL AND ?3 IS NOT NULL AND title IS NOT ?3)
 OR (artist IS NULL AND ?4 IS NOT NULL) OR (albumTitle IS NULL AND ?5 IS NOT NULL)
 OR (durationMs<=0 AND durationMs<>?6) OR (durationSec<=0 AND durationSec<>?7))`

// 在同一个写事务中合并、标记缺失并更新索引，本地和 WebDAV 音源共用。
func reconcileSource(ctx context.Context, tx *sql.Tx, id string, existing []scanReference, entities []songRow, result *sourceScanResult) error {
	return reconcileRows(ctx, tx, id, existing, len(entities), func(i int) (songRow, error) { return entities[i], nil }, result)
}

func reconcileRows(ctx context.Context, tx *sql.Tx, id string, existing []scanReference, count int, read func(int) (songRow, error), result *sourceScanResult) error {
	seen := make(map[string]bool, len(existing))
	for _, old := range existing {
		seen[old.ID] = false
	}
	refresh, err := tx.PrepareContext(ctx, refreshScannedSong)
	if err != nil {
		return err
	}
	defer refresh.Close()
	added, missing := 0, len(existing)
	for i := range count {
		if err := ctx.Err(); err != nil {
			return err
		}
		entity, err := read(i)
		if err != nil {
			return err
		}
		if matched, exists := seen[entity.ID]; exists {
			if !matched {
				seen[entity.ID] = true
				missing--
			}
			if !entity.hasScanTags() {
				_, err := refresh.ExecContext(ctx, nullableString(optionalText(entity.Path)), songTagsVersion,
					nullableString(optionalText(entity.Title)), nullableString(entity.Artist), nullableString(entity.AlbumTitle),
					entity.DurationMs, entity.DurationSec, entity.ID, id)
				if err != nil {
					return err
				}
				continue
			}
			old, _, err := loadSongRow(ctx, tx, entity.ID)
			if err != nil {
				return err
			}
			entity = mergeScannedSong(old, entity)
			if entity == old {
				continue
			}
		} else {
			added++
		}
		if err := upsertSong(ctx, tx, entity); err != nil {
			return err
		}
	}
	// 仅标记本次消失的曲目，已经缺失的曲目仍计入汇总。
	for _, old := range existing {
		if !old.Missing && !seen[old.ID] {
			if _, err := tx.ExecContext(ctx, "UPDATE songs SET missing=1 WHERE id=? AND sourceId=?", old.ID, id); err != nil {
				return err
			}
		}
	}
	err = checkDerivedIndexes(ctx, tx)
	if errors.Is(err, errIndexDirty) {
		err = rebuildDerivedIndexes(ctx, tx)
	}
	if err != nil {
		return err
	}
	*result = sourceScanResult{Scanned: count, Added: added, Missing: missing}
	return nil
}
