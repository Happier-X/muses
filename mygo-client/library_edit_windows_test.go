package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditLocalSourceMovesAndRenames(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	dir := t.TempDir()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	message, err := saveLocalSource(ctx, "l", "  新名称  ", dir)
	if err != nil || message != "已更新音源目录，请扫描以刷新曲库" {
		t.Fatal(message, err)
	}
	var name, path string
	if err := db.QueryRow("SELECT name,path FROM sources WHERE id='l'").Scan(&name, &path); err != nil {
		t.Fatal(err)
	}
	if name != "新名称" || path != resolved {
		t.Fatal(name, path, resolved)
	}
	message, err = saveLocalSource(ctx, "l", "另一个名字", resolved)
	if err != nil || message != "已更新音源名称" {
		t.Fatal(message, err)
	}
	message, err = saveLocalSource(ctx, "l", " 再改 ", "")
	if err != nil || message != "已更新音源名称" {
		t.Fatal(message, err)
	}
	if err := db.QueryRow("SELECT name,path FROM sources WHERE id='l'").Scan(&name, &path); err != nil {
		t.Fatal(err)
	}
	if name != "再改" || path != resolved {
		t.Fatal(name, path)
	}
}

func TestEditLocalSourceRejectsInvalidInput(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	dir := t.TempDir()
	for _, id := range []string{"不存在", "w"} {
		if _, err := saveLocalSource(ctx, id, "名称", dir); err == nil || err.Error() != "找不到本地音源，请刷新列表" {
			t.Fatalf("%s: %v", id, err)
		}
	}
	for _, name := range []string{"  ", strings.Repeat("🎵", 41)} {
		if _, err := saveLocalSource(ctx, "l", name, dir); err == nil || err.Error() != "音源名称应为 1 至 80 个字符" {
			t.Fatalf("%q: %v", name, err)
		}
	}
	if _, err := saveLocalSource(ctx, "l", "名称", filepath.Join(dir, "不存在")); err == nil || err.Error() != "找不到可访问的音乐文件夹" {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := saveLocalSource(ctx, "l", "名称", file); err == nil || err.Error() != "找不到可访问的音乐文件夹" {
		t.Fatal(err)
	}
	var name string
	if err := db.QueryRow("SELECT name FROM sources WHERE id='l'").Scan(&name); err != nil || name != "本地" {
		t.Fatal(name, err)
	}
}

func TestEditLocalSourceRejectsOverlappingFolder(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	root := t.TempDir()
	existing := filepath.Join(root, "音乐")
	sub := filepath.Join(existing, "子目录")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO sources(id,name,type,path,createdAt,updatedAt) VALUES('l2','二号','LOCAL',?,1,1)", existing); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{existing, sub, root} {
		if _, err := saveLocalSource(ctx, "l", "名称", target); err == nil || err.Error() != "该目录与已添加的音乐文件夹重叠，请重新选择" {
			t.Fatalf("%s: %v", target, err)
		}
	}
	other := filepath.Join(root, "其他")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := saveLocalSource(ctx, "l", "名称", other); err != nil {
		t.Fatal(err)
	}
	if _, err := saveLocalSource(ctx, "l2", "二号", ""); err != nil {
		t.Fatal(err)
	}
}
