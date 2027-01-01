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

const libraryPageSize = 64

func loadLibrary(ctx context.Context, out *library) error {
	return loadLibraryPages(ctx, out, nil)
}

// 首屏和完整列表共用一个只读事务与游标，避免两次查询间发生增删造成重行、漏行。
func loadLibraryPages(ctx context.Context, out *library, first func([]song)) error {
	return withLibrary(ctx, false, func(tx *sql.Tx) error {
		tracks, err := readSongPages(ctx, tx, "", "", first)
		if err == nil {
			out.Songs = tracks
		}
		return err
	})
}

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
	var ids []string
	var err error
	if args["scope"] == "favorites" {
		var list library
		list, err = loadFavorites(ctx)
		ids = make([]string, len(list.Songs))
		for i := range list.Songs {
			ids[i] = list.Songs[i].ID
		}
	} else {
		err = withCollection(ctx, field, func(tx *sql.Tx) error {
			var readErr error
			ids, readErr = readQueueIDs(ctx, tx, field, args[field])
			return readErr
		})
	}
	if err != nil {
		return "", nil, err
	}
	if !slices.Contains(ids, args["songId"]) {
		return "", nil, errors.New("歌曲已不在曲库中")
	}
	return args["songId"], ids, nil
}

func collectionSongs(ctx context.Context, field, id string, out *library) error {
	return withCollection(ctx, field, func(tx *sql.Tx) error {
		tracks, err := readSongs(ctx, tx, field, id)
		if err == nil {
			out.Songs = tracks
		}
		return err
	})
}

func withCollection(ctx context.Context, field string, read func(*sql.Tx) error) error {
	if field == "albumId" || field == "artistId" {
		return withIndexedLibrary(ctx, read)
	}
	return withLibrary(ctx, false, read)
}

// 列表和播放队列共用筛选条件及顺序，避免只查编号时被索引改变顺序。
func collectionRows(ctx context.Context, tx *sql.Tx, field, id, columns string) (*sql.Rows, func() (int, error), error) {
	query := " FROM songs WHERE missing=0"
	order := ""
	var args []any
	switch field {
	case "":
		order = " ORDER BY rowid"
	case "favorites":
		query += " AND sourceType<>'ONLINE'"
		order = " ORDER BY title COLLATE NOCASE"
	case "search":
		query += " AND (title LIKE ? COLLATE NOCASE OR artist LIKE ? COLLATE NOCASE OR albumTitle LIKE ? COLLATE NOCASE)"
		order = " ORDER BY title COLLATE NOCASE"
		pattern := "%" + id + "%"
		args = []any{pattern, pattern, pattern}
	case "albumId":
		query += " AND id IN (SELECT songId FROM song_album_cross_ref WHERE albumId=?)"
		args = []any{id}
	case "artistId":
		query += " AND id IN (SELECT songId FROM song_artist_cross_ref WHERE artistId=?)"
		args = []any{id}
	default:
		return nil, nil, errors.New("未知曲库分组")
	}
	// 小结果集直接读完，尤其避免短列表和无命中搜索重复执行模糊匹配。
	count := func() (int, error) {
		var n int
		err := tx.QueryRowContext(ctx, "SELECT count(*)"+query, args...).Scan(&n)
		return n, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+columns+query+order, args...)
	return rows, count, err
}

func compareCollectionSongs(titleA, idA, titleB, idB string) int {
	if c := strings.Compare(strings.ToLower(titleA), strings.ToLower(titleB)); c != 0 {
		return c
	}
	return strings.Compare(idA, idB)
}

func readQueueIDs(ctx context.Context, tx *sql.Tx, field, id string) ([]string, error) {
	columns := "id"
	if field != "" {
		columns = "id,title"
	}
	rows, count, err := collectionRows(ctx, tx, field, id, columns)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if field == "" {
		ids := make([]string, 0, libraryPageSize)
		var key string
		for rows.Next() {
			if len(ids) == libraryPageSize {
				n, err := count()
				if err != nil {
					return nil, err
				}
				ids = slices.Grow(ids, n-len(ids))
			}
			if err := rows.Scan(&key); err != nil {
				return nil, err
			}
			ids = append(ids, key)
		}
		return ids, rows.Err()
	}
	// 专辑和歌手按 Unicode 小写标题排序，不能改用 SQLite 的 ASCII 排序。
	type item struct{ id, title string }
	items := make([]item, 0)
	var track item
	for rows.Next() {
		if err := rows.Scan(&track.id, &track.title); err != nil {
			return nil, err
		}
		track.title = strings.ToLower(track.title)
		items = append(items, track)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(items, func(a, b item) int {
		if c := strings.Compare(a.title, b.title); c != 0 {
			return c
		}
		return strings.Compare(a.id, b.id)
	})
	ids := make([]string, 0, len(items))
	for _, track := range items {
		ids = append(ids, track.id)
	}
	return ids, nil
}

func readSongs(ctx context.Context, tx *sql.Tx, field, id string) ([]song, error) {
	return readSongPages(ctx, tx, field, id, nil)
}

func readSongPages(ctx context.Context, tx *sql.Tx, field, id string, first func([]song)) ([]song, error) {
	// 桌面普通列表只判断封面是否非空值，其他列表仍按 Unicode 去除空白后判断。
	cover := "coverUri IS NOT NULL"
	var hasCover int64
	var uri sql.NullString
	var coverDest any = &hasCover
	if runtime.GOOS == "android" || field == "favorites" || field == "search" {
		cover, coverDest = "coverUri", &uri
	}
	quality := "audioQuality,CASE WHEN audioQuality IS NULL THEN path END"
	if runtime.GOOS != "android" && field != "search" && field != "favorites" {
		quality = "CASE WHEN sourceType!='ONLINE' THEN audioQuality END,CASE WHEN audioQuality IS NULL AND sourceType!='ONLINE' THEN path END"
	}
	rows, count, err := collectionRows(ctx, tx, field, id,
		"id,title,coalesce(artist,''),coalesce(albumTitle,''),durationMs,"+cover+","+quality)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tracks := make([]song, 0, libraryPageSize)
	// 仅在本次读取中共享重复标签，避免把所有不同的专辑名长期留在索引里。
	labels := make(map[string]string)
	share := func(s string) string {
		if existing, ok := labels[s]; ok {
			return existing
		}
		if len(labels) < 4096 {
			labels[s] = s
		}
		return s
	}
	var t song
	var qualityLabel, path sql.NullString
	for rows.Next() {
		if len(tracks) == libraryPageSize {
			if first != nil {
				first(tracks[:len(tracks):len(tracks)])
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			n, err := count()
			if err != nil {
				return nil, err
			}
			tracks = slices.Grow(tracks, n-len(tracks))
		}
		if err := rows.Scan(&t.ID, &t.Title, &t.Artist, &t.Album, &t.DurationMs, coverDest, &qualityLabel, &path); err != nil {
			return nil, err
		}
		t.HasCover = hasCover != 0 || uri.Valid && strings.TrimSpace(uri.String) != ""
		t.Artist, t.Album = share(t.Artist), share(t.Album)
		t.QualityLabel = qualityLabel.String
		if path.Valid {
			t.QualityLabel = audioFormat(path.String)
		}
		t.QualityLabel = share(t.QualityLabel)
		tracks = append(tracks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if field == "albumId" || field == "artistId" {
		slices.SortFunc(tracks, func(a, b song) int {
			return compareCollectionSongs(a.Title, a.ID, b.Title, b.ID)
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
