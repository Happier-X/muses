package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
)

// saveLocalSource 直接更新 Room 的 sources 表；path 为空表示只改显示名称。
func saveLocalSource(ctx context.Context, id, name, path string) (string, error) {
	var message string
	err := withLibrary(ctx, true, func(tx *sql.Tx) error {
		if path == "" {
			if err := renameLocal(ctx, tx, id, name); err != nil {
				return err
			}
			message = "已更新音源名称"
			return nil
		}
		var oldPath string
		err := tx.QueryRowContext(ctx, "SELECT coalesce(path,'') FROM sources WHERE id=? AND type='LOCAL'", id).Scan(&oldPath)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("找不到本地音源，请刷新列表")
		}
		if err != nil {
			return err
		}
		title := strings.TrimSpace(name)
		if title == "" || len(utf16.Encode([]rune(title))) > 80 {
			return errors.New("音源名称应为 1 至 80 个字符")
		}
		root, err := resolveLocalFolder(path)
		if err != nil {
			return err
		}
		if err := requireIndependentLocalFolder(ctx, tx, id, root); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE sources SET name=?,path=?,updatedAt=? WHERE id=? AND type='LOCAL'",
			title, root, time.Now().UnixMilli(), id); err != nil {
			return err
		}
		if root != oldPath {
			message = "已更新音源目录，请扫描以刷新曲库"
		} else {
			message = "已更新音源名称"
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return message, nil
}

func resolveLocalFolder(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("缺少音乐文件夹")
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("找不到可访问的音乐文件夹")
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", errors.New("找不到可访问的音乐文件夹")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", errors.New("找不到可访问的音乐文件夹")
	}
	return filepath.Clean(resolved), nil
}

func comparableLocalPath(path string) string {
	if path == "" {
		return ""
	}
	if resolved, err := resolveLocalFolder(path); err == nil {
		return resolved
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return ""
}

func requireIndependentLocalFolder(ctx context.Context, tx *sql.Tx, id, root string) error {
	rows, err := tx.QueryContext(ctx, "SELECT coalesce(path,'') FROM sources WHERE type='LOCAL' AND id<>?", id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return err
		}
		other := comparableLocalPath(path)
		if other != "" && foldersOverlap(root, other) {
			return errors.New("该目录与已添加的音乐文件夹重叠，请重新选择")
		}
	}
	return rows.Err()
}

func foldersOverlap(a, b string) bool {
	return pathWithin(a, b) || pathWithin(b, a)
}

func pathWithin(child, parent string) bool {
	if runtime.GOOS == "windows" {
		child, parent = strings.ToLower(child), strings.ToLower(parent)
	}
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
