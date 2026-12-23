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
func testRoomLibrary(t *testing.T) (*sql.DB, string) {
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
	raw, err = os.ReadFile("../core/common/src/jvmTest/resources/mygo-personal.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples map[string]map[string]any
	if err = json.Unmarshal(raw, &samples); err != nil {
		t.Fatal(err)
	}
	old := local
	t.Cleanup(func() { local = old })
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		var data []byte
		switch r.URL.Path {
		case "/health":
			data = []byte(`{"ok":true,"app":"muses-engine"}`)
		case "/library/favorite-data":
			data, _ = json.Marshal(samples["favorites"])
		case "/library/history-data", "/library/statistics-data":
			key := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/library/"), "-data")
			payload := map[string]any{"revision": "v1"}
			if r.Method == http.MethodGet {
				for k, v := range samples[key] {
					payload[k] = v
				}
			}
			data, _ = json.Marshal(payload)
		default:
			t.Fatalf("意外请求 %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})}
	return db, path
}

func TestLibraryRoomQueries(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	var all library
	if err := loadLibrary(ctx, &all); err != nil || len(all.Songs) != 3 {
		t.Fatal(all, err)
	}
	for _, tc := range []struct{ route, field, id string }{{"/albums", "albumId", "al"}, {"/artists", "artistId", "ar"}} {
		items, err := loadCollections(ctx, tc.route)
		if err != nil || len(items) != 1 || items[0].CoverSongID != "a" || items[0].SongCount != 2 {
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
		if err := refreshLibraryIndexes(ctx); err != nil {
			t.Fatal(err)
		}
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

func TestPersonalDataContract(t *testing.T) {
	testRoomLibrary(t)
	ctx := t.Context()
	rev, entries, err := loadRecent(ctx, nil, "")
	if err != nil || rev != "v1" || len(entries) != 1 || entries[0].Song.ID != "s" || entries[0].PlayedAt != 4102444800000 || !entries[0].Song.HasCover {
		t.Fatal(rev, entries, err)
	}
	stats, err := loadStatistics(ctx, nil, "")
	if err != nil || stats.TotalListenMS != 1900 || stats.Days["2026-12-01"].ListenMS != 1900 || len(stats.TopSongs) != 1 || stats.TopSongs[0].Title != "回声" {
		t.Fatal(stats, err)
	}
	after := map[string]string{"after": rev}
	if same, _, err := loadRecent(ctx, after, rev); err != nil || same != rev {
		t.Fatal(same, err)
	}
	if same, err := loadStatistics(ctx, after, rev); err != nil || same.Revision != rev {
		t.Fatal(same, err)
	}
	if _, _, err := loadRecent(ctx, after, "other"); err == nil {
		t.Fatal("不应接受缺少历史数据的新版本")
	}
	if _, err := loadStatistics(ctx, after, "other"); err == nil {
		t.Fatal("不应接受缺少统计数据的新版本")
	}
}
