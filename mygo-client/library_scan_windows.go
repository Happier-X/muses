package main

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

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

// prepareLocal 对应原 LocalFolderLibrary.prepare，查找或待创建本地音源目录。
func prepareLocal(ctx context.Context, id, path string) (scanTarget, error) {
	var target scanTarget
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		var sourceID, name, storedPath string
		fresh := false
		if id != "" {
			err := tx.QueryRowContext(ctx, "SELECT id,name,coalesce(path,'') FROM sources WHERE id=? AND type='LOCAL'", id).
				Scan(&sourceID, &name, &storedPath)
			if errors.Is(err, sql.ErrNoRows) {
				return errors.New("找不到本地音源，请刷新列表")
			}
			if err != nil {
				return err
			}
		} else {
			root, err := resolveLocalFolder(path)
			if err != nil {
				return err
			}
			sources, err := localSourceRows(ctx, tx)
			if err != nil {
				return err
			}
			found := false
			for _, source := range sources {
				if source.path != "" && comparableLocalPath(source.path) == root {
					sourceID, name, storedPath, found = source.id, source.name, source.path, true
					break
				}
			}
			if !found {
				if err := requireIndependentLocalFolder(ctx, tx, "", root); err != nil {
					return err
				}
				newID, err := newLocalSourceID(ctx, tx, root)
				if err != nil {
					return err
				}
				sourceID = newID
				name = filepath.Base(root)
				if name == "." || name == string(filepath.Separator) || name == "" {
					name = root
				}
				storedPath = root
				fresh = true
			}
		}
		root, err := resolveLocalFolder(storedPath)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT path FROM songs WHERE sourceId=?", sourceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		known := make([]string, 0)
		for rows.Next() {
			var item string
			if err := rows.Scan(&item); err != nil {
				return err
			}
			known = append(known, item)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		target = scanTarget{ID: sourceID, Root: root, Name: name,
			Cache: filepath.Join(localCacheDirectory(), "local-covers"), Fresh: fresh, Known: known}
		return nil
	})
	if err != nil {
		return scanTarget{}, err
	}
	return target, nil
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

func newLocalSourceID(ctx context.Context, tx *sql.Tx, root string) (string, error) {
	sum := md5.Sum([]byte("windows-local|" + strings.ToLower(root)))
	sum[6] = (sum[6] & 0x0f) | 0x30
	sum[8] = (sum[8] & 0x3f) | 0x80
	candidate := formatUUID(sum[:])
	exists, err := sourceExists(ctx, tx, candidate)
	if err != nil {
		return "", err
	}
	if !exists {
		return candidate, nil
	}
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

func pathKey(path string) string {
	return strings.ToLower(filepath.Clean(path))
}

func newScannedSong(sourceID, file string, track scannedFile) songRow {
	duration := max(track.DurationMS, 0)
	row := songRow{ID: stableSongID(sourceID, file), SourceID: sourceID, SourceType: "LOCAL", Path: file,
		Title: track.Title, DurationMs: duration, DurationSec: duration / 1000, TagsVersion: 0}
	if strings.TrimSpace(row.Title) == "" {
		row.Title = strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	}
	row.Artist = optionalText(track.Artist)
	row.AlbumTitle = optionalText(track.Album)
	if lyrics := optionalText(track.Lyrics); lyrics.Valid {
		row.Lyrics = lyrics
		row.LyricsSource = sql.NullString{String: "embedded", Valid: true}
	}
	row.AudioQuality = optionalText(track.Quality)
	if track.Cover {
		row.CoverURI = sql.NullString{String: filepath.Join(localCacheDirectory(), "local-covers", row.ID), Valid: true}
	}
	if track.Tagged {
		row.TagsVersion = songTagsVersion
	}
	return row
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

func nullableString(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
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

func rebuildDerivedIndexes(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "SELECT id,artist,albumTitle FROM songs WHERE missing=0 ORDER BY rowid")
	if err != nil {
		return err
	}
	type trackRef struct {
		id                 string
		artist, albumTitle sql.NullString
	}
	var all []trackRef
	for rows.Next() {
		var item trackRef
		if err := rows.Scan(&item.id, &item.artist, &item.albumTitle); err != nil {
			rows.Close()
			return err
		}
		all = append(all, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if _, err := tx.ExecContext(ctx, "DELETE FROM song_album_cross_ref"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM song_artist_cross_ref"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM albums"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM artists"); err != nil {
		return err
	}
	if len(all) == 0 {
		return nil
	}

	type group struct {
		name        string
		firstArtist sql.NullString
		songIDs     []string
	}
	type groups struct {
		order []string
		items map[string]*group
	}
	add := func(g *groups, key string, item trackRef, keepArtist bool) {
		entry, ok := g.items[key]
		if !ok {
			entry = &group{name: key}
			g.items[key] = entry
			g.order = append(g.order, key)
		}
		entry.songIDs = append(entry.songIDs, item.id)
		if keepArtist && !entry.firstArtist.Valid && item.artist.Valid {
			entry.firstArtist = item.artist
		}
	}
	albums := &groups{items: map[string]*group{}}
	artists := &groups{items: map[string]*group{}}
	for _, item := range all {
		album := "未知专辑"
		if item.albumTitle.Valid {
			if trimmed := strings.TrimSpace(item.albumTitle.String); trimmed != "" {
				album = trimmed
			}
		}
		add(albums, album, item, true)
		artist := "未知艺术家"
		if item.artist.Valid {
			if trimmed := strings.TrimSpace(item.artist.String); trimmed != "" {
				artist = trimmed
			}
		}
		add(artists, artist, item, false)
	}
	for _, key := range albums.order {
		entry := albums.items[key]
		albumID := "album:" + key
		if _, err := tx.ExecContext(ctx, "INSERT INTO albums(id,title,artist,year,songCount) VALUES(?,?,?,NULL,?)",
			albumID, key, nullableString(entry.firstArtist), len(entry.songIDs)); err != nil {
			return err
		}
		for _, songID := range entry.songIDs {
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO song_album_cross_ref(songId,albumId) VALUES(?,?)", songID, albumID); err != nil {
				return err
			}
		}
	}
	for _, key := range artists.order {
		entry := artists.items[key]
		artistID := "artist:" + key
		if _, err := tx.ExecContext(ctx, "INSERT INTO artists(id,name,albumCount,songCount) VALUES(?,?,0,?)",
			artistID, key, len(entry.songIDs)); err != nil {
			return err
		}
		for _, songID := range entry.songIDs {
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO song_artist_cross_ref(songId,artistId) VALUES(?,?)", songID, artistID); err != nil {
				return err
			}
		}
	}
	return nil
}

// commitLocal 对应原 LocalFolderLibrary.commit 与 RoomSongRepository.replaceSourceSongs。
func commitLocal(ctx context.Context, id, root string, fresh bool, tracks []scannedFile) (sourceScanResult, error) {
	result := sourceScanResult{Scanned: len(tracks)}
	resolvedRoot, err := resolveLocalFolder(root)
	if err != nil {
		return result, err
	}
	err = withLibrary(ctx, true, func(tx *sql.Tx) error {
		now := time.Now().UnixMilli()
		if fresh {
			exists, err := sourceExists(ctx, tx, id)
			if err != nil {
				return err
			}
			if exists {
				return errors.New("音源已变化，请重新扫描")
			}
			if err := requireIndependentLocalFolder(ctx, tx, id, resolvedRoot); err != nil {
				return err
			}
			name := filepath.Base(resolvedRoot)
			if name == "." || name == string(filepath.Separator) || name == "" {
				name = resolvedRoot
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO sources(id,name,type,path,createdAt,updatedAt) VALUES(?,?,'LOCAL',?,?,?)",
				id, name, resolvedRoot, now, now); err != nil {
				return err
			}
		} else {
			var storedPath string
			err := tx.QueryRowContext(ctx, "SELECT coalesce(path,'') FROM sources WHERE id=? AND type='LOCAL'", id).Scan(&storedPath)
			if errors.Is(err, sql.ErrNoRows) {
				return errors.New("找不到本地音源，请刷新列表")
			}
			if err != nil {
				return err
			}
			current, err := resolveLocalFolder(storedPath)
			if err != nil || current != resolvedRoot {
				return errors.New("音源目录已变化，请重新扫描")
			}
		}
		existing, err := loadSourceRows(ctx, tx, id)
		if err != nil {
			return err
		}
		visible := 0
		oldByID := make(map[string]*songRow, len(existing))
		oldByPath := make(map[string]*songRow, len(existing))
		for i := range existing {
			row := &existing[i]
			if !row.Missing {
				visible++
			}
			oldByID[row.ID] = row
			oldByPath[pathKey(row.Path)] = row
		}
		if shouldSkipScan(len(tracks), visible) {
			result = sourceScanResult{Scanned: len(tracks), Skipped: true}
			return nil
		}
		seen := make(map[string]bool, len(tracks))
		entities := make([]songRow, 0, len(tracks))
		for _, track := range tracks {
			file := filepath.Clean(track.Path)
			key := pathKey(file)
			if !pathWithin(file, resolvedRoot) || seen[key] || !supportedAudio(file) {
				return errors.New("扫描结果包含无效路径")
			}
			seen[key] = true
			if old := oldByPath[key]; old != nil {
				copied := *old
				copied.Path = file
				copied.Missing = false
				entities = append(entities, copied)
			} else {
				entities = append(entities, newScannedSong(id, file, track))
			}
		}
		merged := make([]songRow, 0, len(entities))
		scannedIDs := make(map[string]bool, len(entities))
		added := 0
		for _, entity := range entities {
			scannedIDs[entity.ID] = true
			if old := oldByID[entity.ID]; old != nil {
				merged = append(merged, mergeScannedSong(*old, entity))
			} else {
				added++
				merged = append(merged, entity)
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE songs SET missing=1 WHERE sourceId=?", id); err != nil {
			return err
		}
		for _, entity := range merged {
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
		result = sourceScanResult{Scanned: len(tracks), Added: added, Missing: missing}
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}
