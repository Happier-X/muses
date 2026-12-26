package main

import (
	"database/sql"
	"slices"
	"testing"
)

func setupLibrarySearchFixture(t *testing.T) *sql.DB {
	t.Helper()
	db, _ := testRoomLibrary(t)
	if _, err := db.Exec(`INSERT INTO songs(id,sourceId,sourceType,path,title,artist,albumTitle,durationMs,durationSec,tagsVersion,missing,coverUri) VALUES
 ('s1','l','LOCAL','/s1.flac','Alpha','Alpha Band','Alpha Album',1000,1,1,0,'cover.jpg'),
 ('s2','l','LOCAL','/s2.flac','beta',NULL,NULL,2000,2,1,0,NULL),
 ('s3','l','LOCAL','/s3.flac','Alpha Missing',NULL,NULL,1,0,1,1,NULL);
 INSERT INTO albums(id,title,artist,year,songCount) VALUES('album:Alpha Album','Alpha Album','Alpha Band',NULL,1),('album:Other','Other',NULL,NULL,1);
 INSERT INTO artists(id,name,albumCount,songCount) VALUES('artist:Alpha Band','Alpha Band',0,1),('artist:Other','Other',0,1);`); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestSearchLibraryMatchesSongsAlbumsArtists(t *testing.T) {
	setupLibrarySearchFixture(t)
	ctx := t.Context()
	page, albums, artists, err := searchLibrary(ctx, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if page.PageID == "" || page.HasMore || len(page.Songs) != 3 {
		t.Fatalf("歌曲结果不正确：%+v", page)
	}
	found := false
	for _, track := range page.Songs {
		if track.ID == "s1" {
			found = track.HasCover && track.DurationMs == 1000 && track.Artist == "Alpha Band" && track.Album == "Alpha Album"
		}
		if track.ID == "s3" {
			t.Fatal("缺失歌曲不应出现在搜索结果")
		}
	}
	if !found {
		t.Fatal(page.Songs)
	}
	for _, track := range page.Songs {
		if track.ID == "s1" && track.QualityLabel != "FLAC" {
			t.Fatal("曲库搜索结果应带音质标签", track)
		}
	}
	if len(albums) != 1 || albums[0].ID != "album:Alpha Album" || albums[0].SongCount != 1 {
		t.Fatalf("专辑结果不正确：%+v", albums)
	}
	if len(artists) != 1 || artists[0].ID != "artist:Alpha Band" || artists[0].Name != "Alpha Band" {
		t.Fatalf("艺术家结果不正确：%+v", artists)
	}
	page, albums, artists, err = searchLibrary(ctx, " BAND ")
	if err != nil || len(page.Songs) != 1 || page.Songs[0].ID != "s1" || len(albums) != 1 || len(artists) != 1 {
		t.Fatalf("关键词去空格或大小写匹配不正确：%+v %+v %+v %v", page, albums, artists, err)
	}
	page, albums, artists, err = searchLibrary(ctx, " BETA ")
	if err != nil || len(page.Songs) != 1 || page.Songs[0].ID != "s2" || page.Songs[0].HasCover || len(albums) != 0 || len(artists) != 0 {
		t.Fatalf("大小写匹配不正确：%+v %+v %+v %v", page, albums, artists, err)
	}
	if _, _, _, err := searchLibrary(ctx, "  "); err == nil || err.Error() != "请输入曲库搜索关键词" {
		t.Fatal(err)
	}
}

func TestLibrarySearchQueueFiltersMissingAndChecksPage(t *testing.T) {
	db := setupLibrarySearchFixture(t)
	ctx := t.Context()
	page, _, _, err := searchLibrary(ctx, "alp")
	if err != nil || len(page.Songs) < 2 {
		t.Fatalf("搜索页不正确：%+v %v", page, err)
	}
	// 页面建立后把其中一首标记为缺失，队列应排除它。
	if _, err := db.Exec("UPDATE songs SET missing=1 WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	songID, queue, err := libraryQueue(ctx, map[string]string{"scope": "library-search", "pageId": page.PageID, "songId": "s1"})
	if err != nil || songID != "s1" {
		t.Fatal(songID, queue, err)
	}
	expected := []string{}
	for _, track := range page.Songs {
		if track.ID != "a" && track.ID != "0" && track.ID != "s3" && !slices.Contains(expected, track.ID) {
			expected = append(expected, track.ID)
		}
	}
	if !slices.Equal(queue, expected) || slices.Contains(queue, "a") {
		t.Fatalf("队列不正确：%v，期望 %v", queue, expected)
	}
	if _, _, err := libraryQueue(ctx, map[string]string{"scope": "library-search", "pageId": page.PageID, "songId": "a"}); err == nil || err.Error() != "歌曲已不在当前列表中" {
		t.Fatal(err)
	}
	if _, _, err := libraryQueue(ctx, map[string]string{"scope": "library-search", "pageId": page.PageID, "songId": "不存在"}); err == nil || err.Error() != "曲目已不在当前列表中" {
		t.Fatal(err)
	}
	if _, _, err := librarySearchQueue(ctx, "不存在", "s1"); err == nil || err.Error() != "曲目列表已失效，请刷新页面" {
		t.Fatal(err)
	}
	if id, ids, err := libraryQueue(ctx, map[string]string{"scope": "search", "pageId": page.PageID, "songId": "s1"}); err != nil || id != "" || ids != nil {
		t.Fatal("其它作用域应交给原服务", id, ids, err)
	}
}

func TestLibrarySearchQueueKeepsPageOrder(t *testing.T) {
	setupLibrarySearchFixture(t)
	page := registerLibrarySearchPage([]string{"s2", "s1", "s2", "s3", "s1"})
	for range 2 {
		_, queue, err := librarySearchQueue(t.Context(), page, "s1")
		if err != nil || !slices.Equal(queue, []string{"s2", "s1"}) {
			t.Fatalf("应按页面顺序去重并过滤缺失项，得到 %v，错误 %v", queue, err)
		}
		queue[0] = "修改播放队列不应影响原搜索页"
	}
}

func TestLibrarySearchPagesAreCapped(t *testing.T) {
	setupLibrarySearchFixture(t)
	ctx := t.Context()
	first, _, _, err := searchLibrary(ctx, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	for range maxLibrarySearchPages {
		if _, _, _, err := searchLibrary(ctx, "beta"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := librarySearchQueue(ctx, first.PageID, "s1"); err == nil || err.Error() != "曲目列表已失效，请刷新页面" {
		t.Fatal(err)
	}
}
