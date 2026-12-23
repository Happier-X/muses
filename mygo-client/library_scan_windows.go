package main

import (
	"context"
	"crypto/md5"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"time"
)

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
	return randomLocalSourceID()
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
		oldByPath := make(map[string]*songRow, len(existing))
		for i := range existing {
			row := &existing[i]
			if !row.Missing {
				visible++
			}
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
		return reconcileLocal(ctx, tx, id, existing, entities, &result)
	})
	if err != nil {
		return result, err
	}
	return result, nil
}
