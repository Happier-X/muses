package main

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// 每次操作在同一事务中校验结构和访问数据。
func withLibrary(ctx context.Context, write bool, run func(*sql.Tx) error) error {
	path, err := libraryPath(ctx)
	if err != nil {
		return err
	}
	return withLibraryFile(ctx, path, write, run)
}

func withLibraryFile(ctx context.Context, path string, write bool, run func(*sql.Tx) error) error {
	if !filepath.IsAbs(path) {
		return errors.New("曲库路径无效")
	}
	mode := "ro"
	if write {
		mode = "rw"
	}
	db, err := sql.Open(libraryDriver, libraryURI(path, mode))
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err = tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	schema := compiledRoomSchema.Database
	if version != schema.Version {
		return errors.New("曲库版本不兼容，需要 Room v9")
	}
	var hash string
	if err = tx.QueryRowContext(ctx, "SELECT identity_hash FROM room_master_table WHERE id=42").Scan(&hash); err != nil {
		return err
	}
	if hash != schema.IdentityHash {
		return errors.New("曲库结构与 Room v9 不符")
	}
	if err = run(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func loadLibrary(ctx context.Context, out *library) error { return collectionSongs(ctx, "", "", out) }

// 搜索、收藏和历史仍有各自的会话。普通曲库与专辑、艺术家沿用界面的排序。
func libraryQueue(ctx context.Context, body any) (string, []string, error) {
	if args, ok := body.(map[string]string); ok && (args["scope"] == "library-search" || args["scope"] == "lyrics") {
		return librarySearchQueue(ctx, args["pageId"], args["songId"])
	}
	args, ok := body.(map[string]string)
	if !ok || (args["scope"] != "" && args["scope"] != "favorites") {
		return "", nil, nil
	}
	field := ""
	if _, ok := args["albumId"]; ok {
		field = "albumId"
	} else if _, ok := args["artistId"]; ok {
		field = "artistId"
	}
	var list library
	var err error
	if args["scope"] == "favorites" {
		list, err = loadFavorites(ctx, "")
	} else {
		err = collectionSongs(ctx, field, args[field], &list)
	}
	if err != nil {
		return "", nil, err
	}
	ids := make([]string, len(list.Songs))
	for i, t := range list.Songs {
		ids[i] = t.ID
	}
	if !slices.Contains(ids, args["songId"]) {
		return "", nil, errors.New("歌曲已不在曲库中")
	}
	return args["songId"], ids, nil
}

func collectionSongs(ctx context.Context, field, id string, out *library) error {
	read := func(tx *sql.Tx) error {
		tracks, err := readSongs(ctx, tx, field, id)
		if err == nil {
			out.Songs = tracks
		}
		return err
	}
	if field == "albumId" || field == "artistId" {
		return withIndexedLibrary(ctx, read)
	}
	return withLibrary(ctx, false, read)
}

func readSongs(ctx context.Context, tx *sql.Tx, field, id string) ([]song, error) {
	query := "SELECT id,title,coalesce(artist,''),coalesce(albumTitle,''),durationMs,coverUri,audioQuality,path,sourceType FROM songs WHERE missing=0"
	var args []any
	switch field {
	case "":
	case "favorites":
		query += " AND sourceType<>'ONLINE' ORDER BY title COLLATE NOCASE"
	case "albumId":
		query += " AND id IN (SELECT songId FROM song_album_cross_ref WHERE albumId=?)"
		args = []any{id}
	case "artistId":
		query += " AND id IN (SELECT songId FROM song_artist_cross_ref WHERE artistId=?)"
		args = []any{id}
	default:
		return nil, errors.New("未知曲库分组")
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tracks []song
	for rows.Next() {
		var t song
		var cover, quality sql.NullString
		var path, source string
		if err := rows.Scan(&t.ID, &t.Title, &t.Artist, &t.Album, &t.DurationMs, &cover, &quality, &path, &source); err != nil {
			return nil, err
		}
		t.HasCover = cover.Valid && (runtime.GOOS != "android" && field != "favorites" || strings.TrimSpace(cover.String) != "")
		if source != "ONLINE" || runtime.GOOS == "android" {
			t.QualityLabel = quality.String
			if !quality.Valid {
				t.QualityLabel = audioFormat(path)
			}
		}
		tracks = append(tracks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if field == "albumId" || field == "artistId" {
		slices.SortFunc(tracks, func(a, b song) int {
			if c := strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)); c != 0 {
				return c
			}
			return strings.Compare(a.ID, b.ID)
		})
	}
	return tracks, nil
}

func audioFormat(path string) string {
	path, _, _ = strings.Cut(path, "?")
	path, _, _ = strings.Cut(path, "#")
	ext := strings.ToUpper(path[strings.LastIndexByte(path, '.')+1:])
	switch ext {
	case "FLAC", "APE", "WAV", "AIFF", "AIF", "MP3", "AAC", "M4A", "OGG", "OPUS", "WMA":
		return ext
	}
	return ""
}

func loadCollections(ctx context.Context, path string) ([]collection, error) {
	var result []collection
	err := withIndexedLibrary(ctx, func(tx *sql.Tx) error {
		var err error
		result, err = readCollections(ctx, tx, path)
		return err
	})
	return result, err
}

func readCollections(ctx context.Context, tx *sql.Tx, path string) ([]collection, error) {
	var query string
	switch path {
	case "/albums":
		query = `SELECT a.id,a.title,coalesce(a.artist,''),coalesce(a.year,0),'',a.songCount,coalesce(c.cover,'') FROM albums a
 LEFT JOIN (SELECT r.albumId,min(s.id) cover FROM song_album_cross_ref r JOIN songs s ON s.id=r.songId
 WHERE s.missing=0 AND s.coverUri<>'' GROUP BY r.albumId) c ON a.id=c.albumId ORDER BY a.title COLLATE NOCASE`
	case "/artists":
		query = `SELECT a.id,'','',0,a.name,a.songCount,coalesce(c.cover,'') FROM artists a
 LEFT JOIN (SELECT r.artistId,min(s.id) cover FROM song_artist_cross_ref r JOIN songs s ON s.id=r.songId
 WHERE s.missing=0 AND s.coverUri<>'' GROUP BY r.artistId) c ON a.id=c.artistId ORDER BY a.name COLLATE NOCASE`
	default:
		return nil, errors.New("未知曲库分类")
	}
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []collection
	for rows.Next() {
		var item collection
		if err := rows.Scan(&item.ID, &item.Title, &item.Artist, &item.Year, &item.Name, &item.SongCount, &item.CoverSongID); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func loadLibrarySources(ctx context.Context) ([]musicSource, error) {
	var result []musicSource
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT id,name,type,CASE WHEN type='LOCAL' THEN coalesce(path,'') ELSE '' END FROM sources WHERE type<>'ONLINE' ORDER BY createdAt")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item musicSource
			if err := rows.Scan(&item.ID, &item.Name, &item.Type, &item.Path); err != nil {
				return err
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func renameLibrarySource(ctx context.Context, id, name string) (string, error) {
	err := withLibrary(ctx, true, func(tx *sql.Tx) error { return renameLocal(ctx, tx, id, name) })
	if err != nil {
		return "", err
	}
	return "已更新音源名称", nil
}

func renameLocal(ctx context.Context, tx *sql.Tx, id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(utf16.Encode([]rune(name))) > 80 {
		return errors.New("音源名称应为 1 至 80 个字符")
	}
	result, err := tx.ExecContext(ctx, "UPDATE sources SET name=?,updatedAt=? WHERE id=? AND type='LOCAL'", name, time.Now().UnixMilli(), id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("找不到本地音源，请刷新列表")
	}
	return nil
}
