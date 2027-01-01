package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

const pageFixture = `WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<?)
 INSERT INTO songs(id,sourceId,sourceType,path,title,artist,albumTitle,durationMs,durationSec,tagsVersion,missing,coverUri,audioQuality)
 SELECT printf('local-%032d',i),'l','LOCAL','/music/'||i||'.flac','歌曲'||i,'歌手'||(i%100),'专辑'||(i%500),
 180000,180,1,0,'content://media/'||i,'FLAC' FROM seq`

func TestLibraryFirstPageSnapshot(t *testing.T) {
	db, _ := testRoomLibrary(t)
	var list library
	if err := loadLibraryPages(t.Context(), &list, func([]song) { t.Fatal("小曲库不应重复发布") }); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(pageFixture, libraryPageSize); err != nil {
		t.Fatal(err)
	}
	var first []song
	err := loadLibraryPages(t.Context(), &list, func(page []song) {
		if first != nil || len(page) != libraryPageSize || cap(page) != len(page) {
			t.Fatal("首屏必须只发布一次，且不能访问后续曲目")
		}
		first = page
		if _, err := db.Exec("UPDATE songs SET missing=1 WHERE title=?", "歌曲64"); err != nil {
			t.Fatal(err)
		}
	})
	if err != nil || len(list.Songs) != libraryPageSize+3 || !slices.Equal(first, list.Songs[:libraryPageSize]) {
		t.Fatal("首屏和完整列表应来自同一快照", len(list.Songs), err)
	}
	if err := loadLibrary(t.Context(), &list); err != nil || len(list.Songs) != libraryPageSize+2 {
		t.Fatal("刷新应读取新快照", len(list.Songs), err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err = loadLibraryPages(ctx, &list, func([]song) { cancel() })
	if !errors.Is(err, context.Canceled) || len(list.Songs) != libraryPageSize+2 {
		t.Fatal("取消时不得覆盖旧的完整快照", err)
	}
}

func BenchmarkLibraryFirstPage(b *testing.B) {
	db, _ := testRoomLibrary(b)
	if _, err := db.Exec(pageFixture, 9997); err != nil {
		b.Fatal(err)
	}
	var elapsed time.Duration
	for b.Loop() {
		var list library
		start := time.Now()
		err := loadLibraryPages(b.Context(), &list, func([]song) { elapsed += time.Since(start) })
		if err != nil || len(list.Songs) != 10000 {
			b.Fatal(len(list.Songs), err)
		}
	}
	b.ReportMetric(float64(elapsed.Nanoseconds())/float64(b.N), "ns/first-page")
}
