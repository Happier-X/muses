package main

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// 后台下载和标签写回可在 MyGo 未运行时修改曲库。标记与歌曲在同一事务提交。
func trackLibraryChanges(ctx context.Context, tx *sql.Tx) error {
	for _, stmt := range []string{
		"CREATE TABLE IF NOT EXISTS muses_index_dirty (id INTEGER PRIMARY KEY CHECK(id=1))",
		`CREATE TRIGGER IF NOT EXISTS muses_index_insert AFTER INSERT ON songs
 BEGIN INSERT INTO muses_index_dirty SELECT 1 WHERE NOT EXISTS(SELECT 1 FROM muses_index_dirty); END`,
		`CREATE TRIGGER IF NOT EXISTS muses_index_delete AFTER DELETE ON songs
 BEGIN INSERT INTO muses_index_dirty SELECT 1 WHERE NOT EXISTS(SELECT 1 FROM muses_index_dirty); END`,
		`CREATE TRIGGER IF NOT EXISTS muses_index_update AFTER UPDATE OF id,artist,albumTitle,missing ON songs
 WHEN OLD.id IS NOT NEW.id OR OLD.artist IS NOT NEW.artist OR OLD.albumTitle IS NOT NEW.albumTitle OR OLD.missing IS NOT NEW.missing
 BEGIN INSERT INTO muses_index_dirty SELECT 1 WHERE NOT EXISTS(SELECT 1 FROM muses_index_dirty); END`,
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

var errIndexDirty = errors.New("曲库索引待刷新")

// 在读取结果的同一快照检查标记。仅首次使用或歌曲归属变化时切换到写事务。
func withIndexedLibrary(ctx context.Context, run func(*sql.Tx) error) error {
	path, err := libraryPath(ctx)
	if err != nil {
		return err
	}
	err = withLibraryFile(ctx, path, false, func(tx *sql.Tx) error {
		var ready bool
		if err := tx.QueryRowContext(ctx, `SELECT count(*)=4 FROM sqlite_master WHERE name IN
 ('muses_index_dirty','muses_index_insert','muses_index_delete','muses_index_update')`).Scan(&ready); err != nil {
			return err
		}
		if !ready {
			return errIndexDirty
		}
		var dirty bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM muses_index_dirty)").Scan(&dirty); err != nil {
			return err
		}
		if dirty {
			return errIndexDirty
		}
		return run(tx)
	})
	if !errors.Is(err, errIndexDirty) {
		return err
	}
	return withLibraryFile(ctx, path, true, func(tx *sql.Tx) error {
		if err := rebuildDerivedIndexes(ctx, tx); err != nil {
			return err
		}
		return run(tx)
	})
}

func nullableString(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}

func rebuildDerivedIndexes(ctx context.Context, tx *sql.Tx) error {
	if err := trackLibraryChanges(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM muses_index_dirty"); err != nil {
		return err
	}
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
