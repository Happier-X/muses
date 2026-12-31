package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// 用仓库导出的 Room 结构构造隔离曲库，另一个连接模拟仍在使用同一文件的 Room。
func testRoomLibrary(t testing.TB) (*sql.DB, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	t.Setenv("LOCALAPPDATA", root)
	if err := os.MkdirAll(filepath.Join(root, "Muses"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Muses", "engine.json"), []byte(`{"port":23456,"token":"test"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "muses", "muses.db")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	raw, err := os.ReadFile("../core/common/schemas/com.muses.player.core.data.db.MusesDatabase/9.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Database struct {
			Version  int
			Entities []struct {
				TableName, CreateSQL string
				Indices              []struct{ CreateSQL string }
			}
			SetupQueries []string
		}
	}
	if err = json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec("PRAGMA journal_mode=WAL")
	for _, e := range schema.Database.Entities {
		exec(strings.ReplaceAll(e.CreateSQL, "${TABLE_NAME}", e.TableName))
		for _, i := range e.Indices {
			exec(strings.ReplaceAll(i.CreateSQL, "${TABLE_NAME}", e.TableName))
		}
	}
	for _, q := range schema.Database.SetupQueries {
		exec(q)
	}
	exec(fmt.Sprintf("PRAGMA user_version=%d", schema.Database.Version))
	exec(`INSERT INTO songs(id,sourceId,sourceType,path,title,durationMs,durationSec,tagsVersion,missing,coverUri,audioQuality) VALUES
 ('z','l','LOCAL','a.Mp3?x=.flac','Alpha',1500,1,1,0,NULL,NULL),
 ('a','l','LOCAL','b.wav','alpha',1,0,1,0,'cover','SQ'),
 ('0','l','LOCAL','c.wav','失效',1,0,1,1,'other',NULL),
 ('x','l','LOCAL','d.wav','其他',1,0,1,0,'',NULL);
 INSERT INTO albums VALUES('al','专辑',NULL,NULL,2);
 INSERT INTO artists VALUES('ar','歌手',1,2);
 INSERT INTO song_album_cross_ref VALUES('z','al'),('a','al'),('0','al');
 INSERT INTO song_artist_cross_ref VALUES('z','ar'),('a','ar'),('0','ar');
 INSERT INTO sources(id,name,type,path,createdAt,updatedAt) VALUES('l','本地','LOCAL','目录',1,1),('w','远程','WEBDAV','隐藏',2,2),('o','在线','ONLINE',NULL,3,3);`)
	writePersonal(t, map[string]any{"favorite_songs_v1": `[{"liked":true,"track":{"id":"online","reference":"muslx://wy/e30?src=1","title":"线上","artist":"甲","album":"专辑","durationMs":2000,"coverUri":"封面"}},{"liked":false,"track":{"id":"ignored","reference":"muslx://wy/e30"}},{"liked":true,"track":{"id":"bad","reference":"muslx://wy/!"}}]`})
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		var data []byte
		switch r.URL.Path {
		case "/health":
			data = []byte(`{"ok":true,"app":"muses-engine"}`)
		default:
			t.Fatalf("意外请求 %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})}
	return db, path
}

func BenchmarkLargeLibrary(b *testing.B) {
	db, _ := testRoomLibrary(b)
	_, err := db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<9997)
 INSERT INTO songs(id,sourceId,sourceType,path,title,artist,albumTitle,durationMs,durationSec,tagsVersion,missing,coverUri,audioQuality)
 SELECT printf('local-%032d',i),'l','LOCAL','/music/'||i||'.flac','歌曲'||i,'歌手'||(i%100),'专辑'||(i%500),
 180000,180,1,0,'content://media/'||i,'FLAC' FROM seq`)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("load", func(b *testing.B) {
		for b.Loop() {
			var list library
			if err := loadLibrary(b.Context(), &list); err != nil || len(list.Songs) != 10000 {
				b.Fatal(len(list.Songs), err)
			}
		}
	})
	b.Run("queue", func(b *testing.B) {
		args := map[string]string{"songId": "z"}
		for b.Loop() {
			_, ids, err := libraryQueue(b.Context(), args)
			if err != nil || len(ids) != 10000 {
				b.Fatal(len(ids), err)
			}
		}
	})
}

func TestLibraryRoomQueries(t *testing.T) {
	db, _ := testRoomLibrary(t)
	if _, err := db.Exec("UPDATE songs SET albumTitle='专辑',artist='歌手' WHERE id!='x'"); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	var all library
	if err := loadLibrary(ctx, &all); err != nil || len(all.Songs) != 3 {
		t.Fatal(all, err)
	}
	_, order, err := libraryQueue(ctx, map[string]string{"songId": "z"})
	if err != nil || !slices.Equal(order, []string{"z", "a", "x"}) {
		t.Fatal("普通队列未保留曲库顺序", order, err)
	}
	for i, track := range all.Songs {
		if track.ID != order[i] || track.QualityLabel != []string{"MP3", "SQ", "WAV"}[i] {
			t.Fatal("列表与队列顺序不一致或相邻曲目音质混用", track)
		}
	}
	for _, tc := range []struct{ route, field, id string }{{"/albums", "albumId", "album:专辑"}, {"/artists", "artistId", "artist:歌手"}} {
		items, err := loadCollections(ctx, tc.route)
		pos := slices.IndexFunc(items, func(c collection) bool { return c.ID == tc.id })
		if err != nil || len(items) != 2 || pos < 0 || items[pos].CoverSongID != "a" || items[pos].SongCount != 2 {
			t.Fatal(items, err)
		}
		var list library
		if err := collectionSongs(ctx, tc.field, tc.id, &list); err != nil || len(list.Songs) != 2 || list.Songs[0].QualityLabel != "SQ" || list.Songs[1].QualityLabel != "MP3" || list.Songs[1].HasCover {
			t.Fatal(list, err)
		}
		id, ids, err := libraryQueue(ctx, map[string]string{tc.field: tc.id, "songId": "z"})
		if err != nil || id != "z" || !slices.Equal(ids, []string{"a", "z"}) {
			t.Fatal(ids, err)
		}
	}
	if _, _, err := libraryQueue(ctx, map[string]string{"songId": "0"}); err == nil {
		t.Fatal("缺失歌曲进入队列")
	}
	if _, ids, err := libraryQueue(ctx, map[string]string{"scope": "history"}); err != nil || ids != nil {
		t.Fatal("覆盖了历史队列")
	}
}

func TestCollectionRefreshAfterMissingSong(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	if _, err := db.Exec("UPDATE songs SET artist='青山',albumTitle='青山集',coverUri='封面' WHERE id IN ('a','z','0')"); err != nil {
		t.Fatal(err)
	}
	check := func(want []string) {
		t.Helper()
		page, albums, artists, err := searchLibrary(ctx, "青山")
		if err != nil || len(page.Songs) != len(want) || len(albums) != 1 || len(artists) != 1 {
			t.Fatal(page, albums, artists, err)
		}
		for _, track := range page.Songs {
			if !slices.Contains(want, track.ID) {
				t.Fatalf("搜索返回了缺失的歌曲 %s", track.ID)
			}
		}
		for _, tc := range []struct {
			route, field string
			group        collection
		}{{"/albums", "albumId", albums[0]}, {"/artists", "artistId", artists[0]}} {
			items, err := loadCollections(ctx, tc.route)
			if err != nil {
				t.Fatal(err)
			}
			pos := slices.IndexFunc(items, func(item collection) bool { return item.ID == tc.group.ID })
			if pos < 0 || items[pos].CoverSongID != want[0] || items[pos].SongCount != len(want) || tc.group.SongCount != len(want) {
				t.Fatal(tc, items)
			}
			_, ids, err := libraryQueue(ctx, map[string]string{tc.field: tc.group.ID, "songId": "z"})
			if err != nil || !slices.Equal(ids, want) {
				t.Fatal(tc, ids, err)
			}
		}
	}
	check([]string{"a", "z"})
	if _, err := db.Exec("UPDATE songs SET missing=1 WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	check([]string{"z"})
}

func TestLibraryRoomWrites(t *testing.T) {
	db, path := testRoomLibrary(t)
	ctx := t.Context()
	if _, err := renameLibrarySource(ctx, "l", "  新名称  "); err != nil {
		t.Fatal(err)
	}
	for _, tc := range [][2]string{{"w", "禁止"}, {"l", " "}, {"l", strings.Repeat("🎵", 41)}, {"不存在", "名称"}} {
		if _, err := renameLibrarySource(ctx, tc[0], tc[1]); err == nil {
			t.Fatal(tc)
		}
	}
	stop := errors.New("中止")
	err := withLibraryFile(ctx, path, true, func(tx *sql.Tx) error {
		if err := renameLocal(ctx, tx, "l", "不应写入"); err != nil {
			return err
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	sources, err := loadLibrarySources(ctx)
	if err != nil || len(sources) != 2 || sources[0].Name != "新名称" || sources[0].Path != "目录" || sources[1].Path != "" {
		t.Fatal(sources, err)
	}
	for _, q := range []string{"PRAGMA user_version=8", "PRAGMA user_version=9;UPDATE room_master_table SET identity_hash='other'"} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
		if _, err := renameLibrarySource(ctx, "l", "覆盖"); err == nil {
			t.Fatal("接受了不兼容的曲库")
		}
	}
	var name string
	if err := db.QueryRow("SELECT name FROM sources WHERE id='l'").Scan(&name); err != nil || name != "新名称" {
		t.Fatal(name, err)
	}
	missing := filepath.Join(t.TempDir(), "missing.db")
	if err := withLibraryFile(ctx, missing, true, func(*sql.Tx) error { return nil }); err == nil {
		t.Fatal("打开了不存在的曲库")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("创建了空曲库")
	}
}

func TestFavoritesRoomQueue(t *testing.T) {
	db, _ := testRoomLibrary(t)
	if _, err := db.Exec("UPDATE songs SET sourceType='ONLINE' WHERE id='x'"); err != nil {
		t.Fatal(err)
	}
	id, ids, err := libraryQueue(t.Context(), map[string]string{"scope": "favorites", "songId": "online"})
	if err != nil || id != "online" || !slices.Equal(ids, []string{"z", "a", "online"}) {
		t.Fatal(id, ids, err)
	}
}

func TestLibraryIndexExternalWrites(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	check := func(id string, n int) {
		t.Helper()
		var list library
		if err := collectionSongs(ctx, "artistId", id, &list); err != nil || len(list.Songs) != n {
			t.Fatal(id, list, err)
		}
	}
	check("artist:未知艺术家", 3)
	exec("BEGIN;DELETE FROM songs;ROLLBACK;UPDATE songs SET title='改名',artist=artist")
	var count int
	if err := db.QueryRow("SELECT count(*) FROM muses_index_dirty").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	exec(`INSERT INTO songs(id,sourceId,sourceType,path,title,artist,durationMs,durationSec,tagsVersion,missing) VALUES
 ('t','l','LOCAL','t','T',' 新人 ',1,1,1,0),('u','l','LOCAL','u','U','新人',1,1,1,0)`)
	check("artist:新人", 2)
	exec("UPDATE songs SET artist=NULL WHERE id='t'")
	check("artist:新人", 1)
	exec("DELETE FROM songs")
	for _, route := range []string{"/albums", "/artists"} {
		if items, err := loadCollections(ctx, route); err != nil || len(items) != 0 {
			t.Fatal(items, err)
		}
	}
}
