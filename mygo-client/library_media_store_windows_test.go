package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

const mediaRecord = `{"file":"/storage/emulated/0/Music/曲目.flac","path":"content://media/external/audio/media/1","title":"原始标题","artist":"歌手","album":"专辑","lyrics":"第一句\n第二句","coverUri":"file:///covers/1","durationMs":2405,"tagged":true,"audioQuality":"FLAC"}`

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
