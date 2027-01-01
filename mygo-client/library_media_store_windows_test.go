package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

const mediaRecord = `{"file":"/storage/emulated/0/Music/曲目.flac","path":"content://media/external/audio/media/1","title":"原始标题","artist":"歌手","album":"专辑","lyrics":"第一句\n第二句","coverUri":"file:///covers/1","durationMs":2405,"tagged":true,"audioQuality":"FLAC"}`

func commitMediaFolder(ctx context.Context, target mediaFolder, tracks []songRow) (sourceScanResult, error) {
	return commitMediaRows(ctx, target, len(tracks), func(i int) (songRow, error) { return tracks[i], nil })
}

func TestMediaStoreIncrementalRescan(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	target, err := prepareMediaFolder(ctx, "", "/Music")
	if err != nil {
		t.Fatal(err)
	}
	rows := []songRow{
		{ID: "tagged", SourceID: target.id, SourceType: "LOCAL", Path: "a.flac", Title: "甲", TagsVersion: songTagsVersion, Lyrics: optionalText("歌词")},
		{ID: "light", SourceID: target.id, SourceType: "LOCAL", Path: "b.flac", Title: "乙"},
	}
	if _, err := commitMediaFolder(ctx, target, rows); err != nil {
		t.Fatal(err)
	}
	target.fresh = false
	// 按实际落库次数检查，防止先全部标缺失、再恢复成原值。
	if _, err := db.Exec(`CREATE TABLE writes(kind TEXT);
 CREATE TRIGGER count_song AFTER UPDATE ON songs BEGIN INSERT INTO writes VALUES('song'); END;
 CREATE TRIGGER count_index AFTER DELETE ON artists BEGIN INSERT INTO writes VALUES('index'); END;`); err != nil {
		t.Fatal(err)
	}
	check := func(input []songRow, missing, writes int, rebuild bool) {
		t.Helper()
		if _, err := db.Exec("DELETE FROM writes"); err != nil {
			t.Fatal(err)
		}
		result, err := commitMediaFolder(ctx, target, input)
		if err != nil || result.Missing != missing || result.Added != 0 || result.Skipped {
			t.Fatal(result, err)
		}
		var updated int
		var rebuilt bool
		if err := db.QueryRow(`SELECT (SELECT count(*) FROM writes WHERE kind='song'),
 EXISTS(SELECT 1 FROM writes WHERE kind='index')`).Scan(&updated, &rebuilt); err != nil || updated != writes || rebuilt != rebuild {
			t.Fatalf("更新 %d 首，重建索引 %t，错误 %v", updated, rebuilt, err)
		}
	}
	check(rows, 0, 0, false)
	rows[1].Title, rows[1].Path = "新标题", "新文件.flac"
	check(rows, 0, 1, false)
	check(rows[:1], 1, 1, true)
	check(rows[:1], 1, 0, false)
	check(rows, 0, 1, true)
	rows[1].Artist = optionalText("新歌手")
	check(rows, 0, 1, true)
	// 其他连接可能更新了别的音源，不能只用本次写入行数判定索引可用。
	if _, err := db.Exec("UPDATE songs SET artist='外部更新' WHERE id='z'"); err != nil {
		t.Fatal(err)
	}
	check(rows, 0, 0, true)
	check(rows, 0, 0, false)
}

func TestMediaStoreImportAndRescan(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	dir := "/storage/emulated/0/Music"
	target, err := prepareMediaFolder(ctx, "", dir+"/")
	if err != nil || !target.fresh || target.name != "Music" {
		t.Fatal(target, err)
	}
	rows, err := decodeMediaRows(ctx, strings.NewReader(mediaRecord), target.id, 1)
	if err != nil {
		t.Fatal(err)
	}
	first, err := commitMediaFolder(ctx, target, rows)
	if err != nil || first.Added != 1 || first.Scanned != 1 {
		t.Fatal(first, err)
	}
	same, err := prepareMediaFolder(ctx, "", dir)
	if err != nil || same.id != target.id || same.fresh {
		t.Fatal(same, err)
	}
	for _, bad := range []string{dir + "/Live", "/storage/emulated/0", "/storage/../Music", "/", "Music"} {
		if _, err := prepareMediaFolder(ctx, "", bad); err == nil {
			t.Fatalf("错误接受目录 %q", bad)
		}
	}
	if _, err := prepareMediaFolder(ctx, "", dir+"2"); err != nil {
		t.Fatal(err)
	}
	light, err := decodeMediaRows(ctx, strings.NewReader(`{"file":"/storage/emulated/0/Music/曲目.flac","path":"content://media/external/audio/media/3","storeTitle":"占位"}`), target.id, 1)
	if err != nil {
		t.Fatal(err)
	}
	res, err := commitMediaFolder(ctx, same, light)
	if err != nil || res.Added != 0 || res.Skipped {
		t.Fatal(res, err)
	}
	empty, err := commitMediaFolder(ctx, same, nil)
	if err != nil || !empty.Skipped {
		t.Fatal(empty, err)
	}
	var title, path, lyrics, quality, cover string
	var sec int
	err = db.QueryRow("SELECT title,path,lyrics,audioQuality,coverUri,durationSec FROM songs WHERE sourceId=? AND missing=0", target.id).Scan(&title, &path, &lyrics, &quality, &cover, &sec)
	if err != nil || title != "原始标题" || !strings.HasSuffix(path, "/3") || lyrics != "第一句\n第二句" || quality != "FLAC" || cover != "file:///covers/1" || sec != 2 {
		t.Fatal(err, title, path, lyrics, quality, cover, sec)
	}
	if _, err := editMediaFolder(ctx, same.id, "新名称", dir+"2"); err != nil {
		t.Fatal(err)
	}
	if _, err := commitMediaFolder(ctx, same, rows); err == nil {
		t.Fatal("过期扫描覆盖了新目录")
	}
	if _, err := editMediaFolder(ctx, "l", "错误改名", dir+"2/Live"); err == nil {
		t.Fatal("目录重叠仍然更新")
	}
	var name string
	if err := db.QueryRow("SELECT name FROM sources WHERE id='l'").Scan(&name); err != nil || name != "本地" {
		t.Fatal(name, err)
	}
}

func TestMediaStoreRescanKeepsEditedFields(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	target, err := prepareMediaFolder(ctx, "", "/Music")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := decodeMediaRows(ctx, strings.NewReader(mediaRecord+`
{"file":"/Music/b.flac","path":"content://media/2","storeTitle":"乙"}`), target.id, 2)
	if err != nil || rows[1].Lyrics.Valid || rows[1].TagsVersion != 0 || rows[1].Title != "乙" {
		t.Fatal("媒体条目之间残留元数据", rows, err)
	}
	if _, err := commitMediaFolder(ctx, target, rows); err != nil {
		t.Fatal(err)
	}
	target.fresh = false
	if _, err := db.Exec("UPDATE songs SET title='人工',metaTitle='人工',lyrics='保留',missing=1 WHERE id=?", rows[1].ID); err != nil {
		t.Fatal(err)
	}
	light := songRow{ID: rows[1].ID, Path: "content://media/3", Title: "系统", Artist: optionalText("歌手"), DurationMs: 3500, DurationSec: 3}
	result, err := commitMediaFolder(ctx, target, []songRow{light})
	if err != nil || result.Missing != 1 || result.Added != 0 {
		t.Fatal(result, err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM songs WHERE sourceId=? AND missing=0 AND title='人工'
 AND lyrics='保留' AND artist='歌手' AND durationMs=3500 AND tagsVersion=0 AND path='content://media/3'`, target.id).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestMediaStoreRejectPartialScan(t *testing.T) {
	for _, input := range []string{"", mediaRecord[:30], mediaRecord + "\n" + mediaRecord, "{}"} {
		if _, err := decodeMediaRows(t.Context(), strings.NewReader(input), "s", 2); err == nil {
			t.Fatal("接受了不完整或重复的数据")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := decodeMediaRows(ctx, strings.NewReader(mediaRecord), "s", 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestMediaImportLargeLyrics(t *testing.T) {
	for _, mode := range []string{"成功", "取消", "截断", "写入失败"} {
		t.Run(mode, func(t *testing.T) {
			defer activeLocalScan.Store(nil)
			db, _ := testRoomLibrary(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			target, err := prepareMediaFolder(ctx, "", "/Music")
			if err != nil {
				t.Fatal(err)
			}
			cache := t.TempDir()
			dir := cache
			if mode == "写入失败" {
				dir = filepath.Join(cache, "不存在")
			}
			items := make([]mediaEntry, mediaBatchSize+1)
			want := make(map[string]string)
			for i := range items {
				file := fmt.Sprintf("/Music/%d.flac", i)
				items[i] = mediaEntry{File: file, Path: fmt.Sprintf("content://media/%d", i)}
				want[file] = "[00:01]" + file + strings.Repeat("词", 5000+i)
			}
			request := func(_ context.Context, action string, files []string) ([]mediaEntry, error) {
				if action == "list" {
					return items, nil
				}
				if len(files) == 1 {
					entries, err := os.ReadDir(cache)
					if err != nil || len(entries) != 1 {
						t.Fatal("超出预算后应共用一个临时文件", entries, err)
					}
					switch mode {
					case "取消":
						cancel()
					case "截断":
						if err := os.Truncate(filepath.Join(cache, entries[0].Name()), 0); err != nil {
							t.Fatal(err)
						}
						return []mediaEntry{{File: files[0]}}, nil
					}
				}
				tags := make([]mediaEntry, len(files))
				for i, file := range files {
					tags[i] = mediaEntry{File: file, Metadata: &scanMetadata{Fields: map[string]string{"lyrics": want[file]}}}
				}
				return tags, nil
			}
			result, err := importMedia(ctx, target, fstest.MapFS{}, request, dir)
			if entries, readErr := os.ReadDir(cache); readErr != nil || len(entries) != 0 {
				t.Fatal("残留扫描文件", entries, readErr)
			}
			if mode != "成功" {
				var n int
				if err == nil || db.QueryRow("SELECT (SELECT count(*) FROM sources WHERE id=?)+(SELECT count(*) FROM songs WHERE sourceId=?)", target.id, target.id).Scan(&n) != nil || n != 0 {
					t.Fatal("异常导入没有完整回滚", n, err)
				}
				return
			}
			if err != nil || result.Added != len(want) {
				t.Fatal(result, err)
			}
			for file, text := range want {
				var got string
				if err := db.QueryRow("SELECT lyrics FROM songs WHERE id=?", stableSongID(target.id, file)).Scan(&got); err != nil || got != text {
					t.Fatal("歌词丢失或错位", file, err)
				}
			}
		})
	}
}

func TestMediaStoreAtomicImport(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	target, err := prepareMediaFolder(ctx, "", "/storage/primary/Music")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := decodeMediaRows(ctx, strings.NewReader(mediaRecord), target.id, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER fail_media BEFORE INSERT ON artists BEGIN SELECT RAISE(ABORT,'模拟索引失败'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := commitMediaFolder(ctx, target, rows); err == nil {
		t.Fatal("写入失败应回滚")
	}
	var n int
	if err := db.QueryRow("SELECT (SELECT count(*) FROM sources WHERE id=?)+(SELECT count(*) FROM songs WHERE sourceId=?)", target.id, target.id).Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestRefreshSkipsOnlineAndContinuesAfterFailure(t *testing.T) {
	sources := []musicSource{{Name: "在线", Type: "ONLINE"}, {Name: "远程", Type: "WEBDAV"}, {Name: "本地", Type: "LOCAL"}}
	var order []string
	report, err := scanSources(t.Context(), sources, func(source musicSource) (string, error) {
		order = append(order, source.Name)
		if source.Type == "WEBDAV" {
			return "", errors.New("连接失败")
		}
		return "新增 1 首", nil
	})
	if err != nil || strings.Join(order, ",") != "远程,本地" || !strings.Contains(report, "连接失败") || !strings.Contains(report, "新增 1 首") {
		t.Fatal(order, report, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	n := 0
	_, err = scanSources(ctx, sources, func(musicSource) (string, error) { n++; cancel(); return "", ctx.Err() })
	if !errors.Is(err, context.Canceled) || n != 1 {
		t.Fatal(n, err)
	}
}

func TestMediaStoreMetadata(t *testing.T) {
	const header = `{"file":"/storage/emulated/0/Music/曲目.flac","path":"content://media/external/audio/media/9","displayName":"曲目.flac","storeArtist":"系统歌手",`
	for _, tc := range []struct {
		fields, title, artist string
		version               int
	}{
		{`"tagged":true,"storeTitle":"旧标题"}`, "曲目", "", 1},
		{`"tagged":false,"storeTitle":"系统标题"}`, "系统标题", "系统歌手", 0},
		{`"tagged":false}`, "曲目", "系统歌手", 0},
	} {
		rows, err := decodeMediaRows(t.Context(), strings.NewReader(header+tc.fields), "local", 1)
		if err != nil {
			t.Fatal(err)
		}
		row := rows[0]
		if row.ID != "f0bf4867ab148c8de6ed26345e1edd9ccccddf6ea0afaa34a7b77dab1fcd86c4" || row.Title != tc.title || row.Artist.String != tc.artist || row.TagsVersion != tc.version {
			t.Fatalf("媒体库歌曲编号或标签回退错误：%+v", row)
		}
	}
}

func decodeMediaRows(ctx context.Context, r io.Reader, sourceID string, count int) ([]songRow, error) {
	items, err := readMediaEntries(ctx, r, count, "", false)
	if err != nil {
		return nil, err
	}
	rows := make([]songRow, len(items))
	for i, item := range items {
		rows[i] = item.song(sourceID)
	}
	return rows, nil
}
