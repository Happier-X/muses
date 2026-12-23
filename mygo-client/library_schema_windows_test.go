package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLibrarySchemaMatchesRoomExport(t *testing.T) {
	source, err := os.ReadFile("../core/common/schemas/com.muses.player.core.data.db.MusesDatabase/9.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(source) != string(roomSchemaJSON) {
		t.Fatal("library_schema.json 与 Room 导出的 9.json 不一致，请重新复制")
	}
}

// buildRoomSchema 使用仓库导出的 Room 结构构造指定版本的曲库。
func buildRoomSchema(t *testing.T, path string, version int, skip ...string) {
	t.Helper()
	raw, err := os.ReadFile(fmt.Sprintf("../core/common/schemas/com.muses.player.core.data.db.MusesDatabase/%d.json", version))
	if err != nil {
		t.Fatal(err)
	}
	var schema roomSchema
	if err = json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	for _, entity := range schema.Database.Entities {
		if slices.Contains(skip, entity.TableName) {
			continue
		}
		exec(strings.ReplaceAll(entity.CreateSQL, "${TABLE_NAME}", entity.TableName))
		for _, index := range entity.Indices {
			exec(strings.ReplaceAll(index.CreateSQL, "${TABLE_NAME}", entity.TableName))
		}
	}
	for _, query := range schema.Database.SetupQueries {
		exec(query)
	}
	exec(fmt.Sprintf("PRAGMA user_version = %d", version))
}

func roomState(t *testing.T, path string) (version int, hash string, tables map[string]bool, columns map[string]bool) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version == 9 {
		if err = db.QueryRow("SELECT identity_hash FROM room_master_table WHERE id=42").Scan(&hash); err != nil {
			t.Fatal(err)
		}
	}
	tables = map[string]bool{}
	rows, err := db.Query("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables[name] = true
	}
	rows.Close()
	columns = map[string]bool{}
	rows, err = db.Query("PRAGMA table_info(songs)")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var cid, notNull, pk int
		var name, kind string
		var def sql.NullString
		if err = rows.Scan(&cid, &name, &kind, &notNull, &def, &pk); err != nil {
			t.Fatal(err)
		}
		columns[name] = true
	}
	rows.Close()
	return version, hash, tables, columns
}

func TestEnsureLibraryDatabaseCreatesRoomV9(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "muses.db")
	ctx := t.Context()
	if err := ensureLibraryDatabase(ctx, path); err != nil {
		t.Fatal(err)
	}
	version, hash, tables, columns := roomState(t, path)
	if version != 9 || hash != compiledRoomSchema.Database.IdentityHash {
		t.Fatal(version, hash)
	}
	for _, table := range []string{"songs", "albums", "artists", "song_album_cross_ref", "song_artist_cross_ref", "sources", "room_master_table"} {
		if !tables[table] {
			t.Fatalf("缺少表 %s", table)
		}
	}
	if !columns["missing"] || !columns["audioQuality"] {
		t.Fatal(columns)
	}
	if err := ensureLibraryDatabase(ctx, path); err != nil {
		t.Fatal("重复打开已建好的曲库失败：", err)
	}
	var tracks int
	if err := withLibraryFile(ctx, path, false, func(tx *sql.Tx) error {
		return tx.QueryRow("SELECT count(*) FROM songs").Scan(&tracks)
	}); err != nil || tracks != 0 {
		t.Fatal(tracks, err)
	}
}

func TestWithLibraryCreatesAndReadsWindowsDatabase(t *testing.T) {
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	var tracks int
	if err := withLibrary(t.Context(), false, func(tx *sql.Tx) error {
		return tx.QueryRow("SELECT count(*) FROM songs").Scan(&tracks)
	}); err != nil || tracks != 0 {
		t.Fatal(tracks, err)
	}
	path := filepath.Join(root, "muses", "muses.db")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if err := withLibrary(t.Context(), true, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO songs(id,sourceId,sourceType,path,title,durationMs,durationSec,tagsVersion,missing) VALUES('a','l','LOCAL','/a.mp3','歌',1000,1,1,0)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := withLibrary(t.Context(), false, func(tx *sql.Tx) error {
		return tx.QueryRow("SELECT count(*) FROM songs").Scan(&tracks)
	}); err != nil || tracks != 1 {
		t.Fatal(tracks, err)
	}
}

func TestEnsureLibraryDatabaseMigratesV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "muses.db")
	buildRoomSchema(t, path, 2, "playlists", "playlist_songs")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO songs(id,sourceId,sourceType,path,title,artist,albumTitle,durationMs,durationSec,coverUri,lyrics,tagsVersion)
 VALUES('s','l','LOCAL','/a.flac','标题','歌手','专辑',1000,1,NULL,'歌词',1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err := ensureLibraryDatabase(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	version, hash, tables, columns := roomState(t, path)
	if version != 9 || hash != compiledRoomSchema.Database.IdentityHash {
		t.Fatal(version, hash)
	}
	for _, column := range []string{"lyricsFormat", "lyricsSource", "metaTitle", "metaCover", "missing", "audioQuality"} {
		if !columns[column] {
			t.Fatalf("缺少列 %s", column)
		}
	}
	if columns["replayGainTrackDb"] || tables["playlists"] || tables["playlist_songs"] {
		t.Fatal(columns, tables)
	}
	if err := withLibraryFile(t.Context(), path, false, func(tx *sql.Tx) error {
		var title string
		if err := tx.QueryRow("SELECT title FROM songs WHERE id='s'").Scan(&title); err != nil {
			return err
		}
		if title != "标题" {
			t.Fatal(title)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureLibraryDatabaseMigratesV5WithPlaylists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "muses.db")
	buildRoomSchema(t, path, 5)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO songs(id,sourceId,sourceType,path,title,durationMs,durationSec,replayGainTrackDb,tagsVersion)
 VALUES('s','l','LOCAL','/a.flac','标题',1000,1,-6.5,1);
 INSERT INTO playlists VALUES('p','旧歌单',1,1);
 INSERT INTO playlist_songs VALUES('p','s',1);`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err := ensureLibraryDatabase(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	version, hash, tables, columns := roomState(t, path)
	if version != 9 || hash != compiledRoomSchema.Database.IdentityHash {
		t.Fatal(version, hash)
	}
	if columns["replayGainTrackDb"] || tables["playlists"] || tables["playlist_songs"] {
		t.Fatal(columns, tables)
	}
	if err := withLibraryFile(t.Context(), path, false, func(tx *sql.Tx) error {
		var title string
		return tx.QueryRow("SELECT title FROM songs WHERE id='s'").Scan(&title)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureLibraryDatabaseRejectsIncompatibleDatabase(t *testing.T) {
	ctx := t.Context()
	newer := filepath.Join(t.TempDir(), "newer.db")
	buildRoomSchema(t, newer, 9)
	if err := withSQLite(newer, "PRAGMA user_version = 10"); err != nil {
		t.Fatal(err)
	}
	if err := ensureLibraryDatabase(ctx, newer); err == nil {
		t.Fatal("接受了更高版本的曲库")
	}
	unknown := filepath.Join(t.TempDir(), "unknown.db")
	buildRoomSchema(t, unknown, 9)
	if err := withSQLite(unknown, "PRAGMA user_version = 0"); err != nil {
		t.Fatal(err)
	}
	if err := ensureLibraryDatabase(ctx, unknown); err == nil {
		t.Fatal("接受了版本无法识别的曲库")
	}
	wrongHash := filepath.Join(t.TempDir(), "wrong-hash.db")
	buildRoomSchema(t, wrongHash, 9)
	if err := withSQLite(wrongHash, "UPDATE room_master_table SET identity_hash='other' WHERE id=42"); err != nil {
		t.Fatal(err)
	}
	if err := ensureLibraryDatabase(ctx, wrongHash); err == nil {
		t.Fatal("接受了结构标识不符的曲库")
	}
}

func withSQLite(path, statement string) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec(statement)
	return err
}
