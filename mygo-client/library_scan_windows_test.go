package main

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalScanPrepareAndCommit(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	dir := t.TempDir()
	target, err := prepareLocal(ctx, "", dir)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if target.ID == "" || target.Root != resolved || target.Name != filepath.Base(resolved) ||
		!target.Fresh || target.Known == nil || len(target.Known) != 0 ||
		filepath.Base(target.Cache) != "local-covers" {
		t.Fatalf("准备扫描结果不正确：%+v", target)
	}
	payload := func(count int) []scannedFile {
		tracks := make([]scannedFile, 0, count)
		for i := 0; i < count; i++ {
			tracks = append(tracks, scannedFile{
				Path:       filepath.Join(target.Root, fmt.Sprintf("歌曲%d.flac", i)),
				Title:      "原始标题",
				Album:      "原始专辑",
				DurationMS: 12345,
				Tagged:     true,
			})
		}
		return tracks
	}
	result, err := commitLocal(ctx, target.ID, target.Root, true, payload(10))
	if err != nil || result.Added != 10 || result.Scanned != 10 || result.Skipped || result.Missing != 0 {
		t.Fatalf("首次提交不正确：%+v %v", result, err)
	}
	var sourceType, sourcePath string
	if err := db.QueryRow("SELECT type,path FROM sources WHERE id=?", target.ID).Scan(&sourceType, &sourcePath); err != nil || sourceType != "LOCAL" || sourcePath != resolved {
		t.Fatal(sourceType, sourcePath, err)
	}
	songID := stableSongID(target.ID, filepath.Join(target.Root, "歌曲0.flac"))
	var title, album string
	var durationMs, durationSec int64
	var tagsVersion int
	if err := db.QueryRow("SELECT title,albumTitle,durationMs,durationSec,tagsVersion FROM songs WHERE id=?", songID).
		Scan(&title, &album, &durationMs, &durationSec, &tagsVersion); err != nil {
		t.Fatal(err)
	}
	if title != "原始标题" || album != "原始专辑" || durationMs != 12345 || durationSec != 12 || tagsVersion != 1 {
		t.Fatal(title, album, durationMs, durationSec, tagsVersion)
	}
	var albumCount, artistCount, albumRefs, artistRefs int
	if err := db.QueryRow("SELECT songCount FROM albums WHERE id='album:原始专辑'").Scan(&albumCount); err != nil || albumCount != 10 {
		t.Fatal(albumCount, err)
	}
	// 夹具中未填歌手的可见歌曲也归入未知艺术家。
	if err := db.QueryRow("SELECT songCount FROM artists WHERE id='artist:未知艺术家'").Scan(&artistCount); err != nil || artistCount != 13 {
		t.Fatal(artistCount, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM song_album_cross_ref WHERE albumId='album:原始专辑'").Scan(&albumRefs); err != nil || albumRefs != 10 {
		t.Fatal(albumRefs, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM song_artist_cross_ref WHERE artistId='artist:未知艺术家'").Scan(&artistRefs); err != nil || artistRefs != 13 {
		t.Fatal(artistRefs, err)
	}
	target, err = prepareLocal(ctx, target.ID, "")
	if err != nil || target.Fresh || len(target.Known) != 10 {
		t.Fatalf("再次准备不正确：%+v %v", target, err)
	}
	if _, err := db.Exec("UPDATE songs SET title='手动修改' WHERE id=?", songID); err != nil {
		t.Fatal(err)
	}
	result, err = commitLocal(ctx, target.ID, target.Root, false, payload(4))
	if err != nil || !result.Skipped || result.Scanned != 4 {
		t.Fatalf("锐减保护未生效：%+v %v", result, err)
	}
	if result, err = commitLocal(ctx, target.ID, target.Root, false, payload(5)); err != nil || result.Missing != 5 || result.Added != 0 {
		t.Fatalf("部分缺失统计不正确：%+v %v", result, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM songs WHERE sourceId=? AND missing=1", target.ID).Scan(&albumRefs); err != nil || albumRefs != 5 {
		t.Fatal(albumRefs, err)
	}
	if result, err = commitLocal(ctx, target.ID, target.Root, false, payload(0)); err != nil || !result.Skipped {
		t.Fatalf("空扫描应跳过：%+v %v", result, err)
	}
	if result, err = commitLocal(ctx, target.ID, target.Root, false, payload(10)); err != nil || result.Added != 0 || result.Missing != 0 {
		t.Fatalf("完整重扫不正确：%+v %v", result, err)
	}
	if err := db.QueryRow("SELECT title FROM songs WHERE id=?", songID).Scan(&title); err != nil || title != "手动修改" {
		t.Fatal(title, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM songs WHERE sourceId=? AND missing=0", target.ID).Scan(&albumRefs); err != nil || albumRefs != 10 {
		t.Fatal(albumRefs, err)
	}
}

func TestCommitLocalBuildsNewTrackFields(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	dir := t.TempDir()
	target, err := prepareLocal(ctx, "", dir)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(target.Root, "a.b.flac")
	track := scannedFile{Path: file, Lyrics: "歌词", DurationMS: 1500, Quality: "FLAC", Cover: true, Tagged: false}
	result, err := commitLocal(ctx, target.ID, target.Root, true, []scannedFile{track})
	if err != nil || result.Added != 1 {
		t.Fatal(result, err)
	}
	songID := stableSongID(target.ID, file)
	var title, lyrics, lyricsSource, quality, cover string
	var durationSec int64
	var tagsVersion int
	if err := db.QueryRow("SELECT title,lyrics,lyricsSource,audioQuality,coverUri,durationSec,tagsVersion FROM songs WHERE id=?", songID).
		Scan(&title, &lyrics, &lyricsSource, &quality, &cover, &durationSec, &tagsVersion); err != nil {
		t.Fatal(err)
	}
	if title != "a.b" || lyrics != "歌词" || lyricsSource != "embedded" || quality != "FLAC" ||
		durationSec != 1 || tagsVersion != 0 || !strings.HasSuffix(filepath.ToSlash(cover), "local-covers/"+songID) {
		t.Fatal(title, lyrics, lyricsSource, quality, cover, durationSec, tagsVersion)
	}
	var artist, album sql.NullString
	if err := db.QueryRow("SELECT artist,albumTitle FROM songs WHERE id=?", songID).Scan(&artist, &album); err != nil {
		t.Fatal(err)
	}
	if artist.Valid || album.Valid {
		t.Fatal(artist, album)
	}
	// 已存在路径只沿用库内行，不因重扫覆盖手动信息。
	if _, err := commitLocal(ctx, target.ID, target.Root, false, []scannedFile{{Path: file, Title: "新标题", Tagged: true}}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT title FROM songs WHERE id=?", songID).Scan(&title); err != nil || title != "a.b" {
		t.Fatal(title, err)
	}
}

func TestCommitLocalRejectsInvalidInput(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	dir := t.TempDir()
	other := t.TempDir()
	target, err := prepareLocal(ctx, "", dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := commitLocal(ctx, target.ID, target.Root, true, []scannedFile{{Path: filepath.Join(other, "a.flac")}}); err == nil || err.Error() != "扫描结果包含无效路径" {
		t.Fatal(err)
	}
	if _, err := commitLocal(ctx, target.ID, target.Root, true, []scannedFile{{Path: filepath.Join(target.Root, "a.txt")}}); err == nil || err.Error() != "扫描结果包含无效路径" {
		t.Fatal(err)
	}
	file := filepath.Join(target.Root, "a.flac")
	if _, err := commitLocal(ctx, target.ID, target.Root, true, []scannedFile{{Path: file}, {Path: file}}); err == nil || err.Error() != "扫描结果包含无效路径" {
		t.Fatal(err)
	}
	if _, err := commitLocal(ctx, target.ID, target.Root, true, []scannedFile{{Path: file, Tagged: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := commitLocal(ctx, target.ID, target.Root, true, []scannedFile{{Path: file}}); err == nil || err.Error() != "音源已变化，请重新扫描" {
		t.Fatal(err)
	}
	if _, err := commitLocal(ctx, target.ID, other, false, []scannedFile{{Path: file}}); err == nil || err.Error() != "音源目录已变化，请重新扫描" {
		t.Fatal(err)
	}
	if _, err := commitLocal(ctx, "不存在", target.Root, false, nil); err == nil || err.Error() != "找不到本地音源，请刷新列表" {
		t.Fatal(err)
	}
	if _, err := prepareLocal(ctx, "不存在", ""); err == nil || err.Error() != "找不到本地音源，请刷新列表" {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM songs WHERE sourceId=?", target.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestStartupIndexRebuildIsAtomic(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	if _, err := db.Exec(`UPDATE songs SET albumTitle=' 专辑 ',artist=' 歌手 ' WHERE id='a';
 UPDATE songs SET albumTitle='专辑' WHERE id='z';
 UPDATE songs SET missing=1 WHERE id='x';`); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		var count, artists, links int
		if err := db.QueryRow(`SELECT songCount,(SELECT count(*) FROM artists),(SELECT count(*) FROM song_artist_cross_ref) FROM albums WHERE id='album:专辑'`).Scan(&count, &artists, &links); err != nil || count != 2 || artists != 2 || links != 2 {
			t.Fatal(count, artists, links, err)
		}
	}
	if _, err := loadCollections(ctx, "/albums"); err != nil {
		t.Fatal(err)
	}
	check()
	if _, err := db.Exec(`UPDATE songs SET artist=NULL,albumTitle=NULL; CREATE TRIGGER fail_index BEFORE INSERT ON artists BEGIN SELECT RAISE(ABORT,'模拟写入失败'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCollections(ctx, "/albums"); err == nil {
		t.Fatal("重建失败必须回滚")
	}
	check()
	if _, err := db.Exec("DROP TRIGGER fail_index"); err != nil {
		t.Fatal(err)
	}
	if items, err := loadCollections(ctx, "/albums"); err != nil || len(items) != 1 || items[0].ID != "album:未知专辑" {
		t.Fatal(items, err)
	}
}
