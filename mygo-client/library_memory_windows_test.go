package main

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func BenchmarkLibraryMemory(b *testing.B) {
	b.Run("lyrics", func(b *testing.B) {
		var text strings.Builder
		for i := range 240 {
			fmt.Fprintf(&text, "[%d,3000]%s\n", i*3000, strings.Repeat("<0,100,0>字", 20))
		}
		for b.Loop() {
			lines := storedLyrics(text.String(), "krc")
			if len(lines) != 240 || len(lines[0].Syllables) != 20 {
				b.Fatal("逐字歌词不完整")
			}
		}
	})
	b.Run("pages", func(b *testing.B) {
		pages := make([][]catalogSong, 12)
		for i := range pages {
			for j := range 100 {
				pages[i] = append(pages[i], catalogSong{Platform: "wy", SongID: strconv.Itoa(i*100 + j), Name: "测试", MusicInfoJSON: "{}"})
			}
		}
		for b.Loop() {
			var c catalogSession
			var parent string
			for _, page := range pages {
				id, err := c.register("wy", parent, "flac", page)
				if err != nil {
					b.Fatal(err)
				}
				parent = id
			}
			if len(c.selectTracks([]string{parent}, nil)) != 1200 {
				b.Fatal("翻页后曲目不完整")
			}
		}
	})
	b.Run("media", func(b *testing.B) {
		var data strings.Builder
		for i := range 10000 {
			fmt.Fprintf(&data, `{"file":"/Music/%d.flac","path":"content://media/%d","storeTitle":"测试"}`, i, i)
		}
		for b.Loop() {
			if rows, err := readMediaEntries(b.Context(), strings.NewReader(data.String()), 10000, "/Music", false); err != nil || len(rows) != 10000 {
				b.Fatal(len(rows), err)
			}
		}
	})
	b.Run("search", func(b *testing.B) {
		db, _ := testRoomLibrary(b)
		_, err := db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<10000)
 INSERT INTO songs(id,sourceId,sourceType,path,title,artist,albumTitle,durationMs,durationSec,tagsVersion,missing,audioQuality)
 SELECT 'track'||i,'l','LOCAL',i||'.flac','曲目'||i,'歌手'||(i%50),'专辑'||(i%200),180000,180,1,0,'FLAC' FROM seq`)
		if err != nil {
			b.Fatal(err)
		}
		if _, _, _, err := searchLibrary(b.Context(), "曲目"); err != nil {
			b.Fatal(err)
		}
		for b.Loop() {
			if page, _, _, err := searchLibrary(b.Context(), "曲目"); err != nil || len(page.Songs) != 10000 {
				b.Fatal(len(page.Songs), err)
			}
		}
	})
	b.Run("rescan", func(b *testing.B) {
		db, _ := testRoomLibrary(b)
		ctx := b.Context()
		target, err := prepareMediaFolder(ctx, "", "/Music")
		if err != nil {
			b.Fatal(err)
		}
		tracks := make([]songRow, 500)
		for i := range tracks {
			tracks[i] = mediaEntry{File: fmt.Sprintf("/Music/%d.flac", i), Path: fmt.Sprintf("content://media/%d", i), StoreTitle: "测试"}.song(target.id)
		}
		if _, err := commitMediaFolder(ctx, target, tracks); err != nil {
			b.Fatal(err)
		}
		target.fresh = false
		if _, err := db.Exec("UPDATE songs SET lyrics=? WHERE sourceId=?", strings.Repeat("x", 16<<10), target.id); err != nil {
			b.Fatal(err)
		}
		for b.Loop() {
			if result, err := commitMediaFolder(ctx, target, tracks); err != nil || result.Scanned != len(tracks) || result.Skipped {
				b.Fatal(result, err)
			}
		}
	})
}
