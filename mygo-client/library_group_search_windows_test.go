package main

import (
	"context"
	"errors"
	"testing"
	"unicode"
)

func TestGroupSearchUnicodeCase(t *testing.T) {
	// Unicode 数据更新后，新出现的非 ASCII 大写映射也必须走 Go 匹配。
	for _, interval := range unicode.CaseRanges {
		for r := rune(interval.Lo); r <= rune(interval.Hi); r++ {
			lower := unicode.ToLower(r)
			if r <= unicode.MaxASCII || lower == r {
				continue
			}
			if album, artist, _ := groupSearchConditions(string(lower)); album != "" || artist != "" {
				t.Fatalf("SQLite 无法将 %q 转换为 %q", r, lower)
			}
		}
	}
}

func TestSearchLibraryGroupText(t *testing.T) {
	db, _ := testRoomLibrary(t)
	_, err := db.Exec(`INSERT INTO songs(id,sourceId,sourceType,path,title,artist,albumTitle,durationMs,durationSec,tagsVersion,missing) VALUES
 ('one','l','LOCAL','1.flac','独唱','Kİ南方','a_%南方',1000,1,1,0),
 ('two','l','LOCAL','2.flac','合唱','乐队B','B南方',1000,1,1,0),
 ('three','l','LOCAL','3.flac','专辑','乐队A','C南方',1000,1,1,0)`)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for _, tc := range []struct {
		term          string
		album, artist string
	}{
		{"KI南方", "a_%南方", "Kİ南方"},
		{"乐队b", "B南方", "乐队B"},
		{"_%", "a_%南方", ""},
		{"_%南方", "a_%南方", ""},
		{"不存在", "", ""},
	} {
		page, albums, artists, err := searchLibrary(ctx, tc.term)
		if err != nil || len(albums) > 1 || len(artists) > 1 {
			t.Fatalf("关键词 %q 的分组不符 %v %v %v", tc.term, albums, artists, err)
		}
		var album, artist string
		if len(albums) == 1 {
			album = albums[0].Title
		}
		if len(artists) == 1 {
			artist = artists[0].Name
		}
		if album != tc.album || artist != tc.artist {
			t.Fatalf("关键词 %q 的专辑、歌手不符 %q %q", tc.term, album, artist)
		}
		if tc.term == "_%" && len(page.Songs) != 6 {
			t.Fatal("歌曲应保留 LIKE 通配，而分组使用字面匹配", page.Songs)
		}
	}
	page, albums, _, err := searchLibrary(ctx, "南方")
	if err != nil || len(page.Songs) != 3 || len(albums) != 3 || albums[0].Title != "a_%南方" || albums[1].Title != "B南方" || albums[2].Title != "C南方" {
		t.Fatal(page, albums, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, _, err := searchLibrary(canceled, "南方"); !errors.Is(err, context.Canceled) {
		t.Fatal("已取消的搜索未停止", err)
	}
}

func BenchmarkLibraryGroupSearch(b *testing.B) {
	db, _ := testRoomLibrary(b)
	_, err := db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<10000)
 INSERT INTO songs(id,sourceId,sourceType,path,title,artist,albumTitle,durationMs,durationSec,tagsVersion,missing,audioQuality)
 SELECT 'song'||i,'l','LOCAL',i||'.flac','曲目'||i,'歌手'||(i%1000),'专辑'||(i%5000),1000,1,1,0,'FLAC' FROM seq`)
	if err != nil {
		b.Fatal(err)
	}
	if _, _, _, err := searchLibrary(b.Context(), "初始化"); err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct {
		term                   string
		songs, albums, artists int
	}{
		{"未命中", 0, 0, 0}, {"专辑4999", 2, 1, 0}, {"歌手999", 10, 5, 1}, {"曲目", 10000, 0, 0}, {"none", 0, 0, 0},
	} {
		b.Run(tc.term, func(b *testing.B) {
			for b.Loop() {
				page, albums, artists, err := searchLibrary(b.Context(), tc.term)
				if err != nil || len(page.Songs) != tc.songs || len(albums) != tc.albums || len(artists) != tc.artists {
					b.Fatal(err, len(page.Songs), len(albums), len(artists))
				}
			}
		})
	}
}
