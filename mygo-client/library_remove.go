package main

import (
	"context"
	"database/sql"
	"errors"
)

func removeLibrarySource(ctx context.Context, id, kind string) ([]string, error) {
	if kind != "LOCAL" && kind != "WEBDAV" {
		return nil, errors.New("不支持的音源类型")
	}
	return removeSourceAndSongs(ctx, id, kind)
}

// 在线音源只能由脚本管理器在备份文件后调用，普通音源入口仍限制为本地与 WebDAV。
func removeSourceAndSongs(ctx context.Context, id, kind string) ([]string, error) {
	if !sourceChanges.TryLock() {
		return nil, errors.New("正在更改其他音源，请稍后重试")
	}
	defer sourceChanges.Unlock()
	ids := make([]string, 0)
	remove := func(tx *sql.Tx) error {
		var sourceType string
		err := tx.QueryRowContext(ctx, "SELECT type FROM sources WHERE id=?", id).Scan(&sourceType)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && sourceType != kind) {
			return errors.New("找不到音源，请刷新列表")
		}
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT id FROM songs WHERE sourceId=?", id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var songID string
			if err := rows.Scan(&songID); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, songID)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if _, err := tx.ExecContext(ctx, "DELETE FROM songs WHERE sourceId=?", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sources WHERE id=?", id); err != nil {
			return err
		}
		return rebuildDerivedIndexes(ctx, tx)
	}
	var err error
	if kind == "WEBDAV" {
		var old davRecord
		err = withLibrary(ctx, false, func(tx *sql.Tx) error {
			var e error
			old, e = readDavRecord(ctx, tx, id)
			return e
		})
		if err == nil {
			err = changeDavSource(ctx, old, davRecord{}, "", platformDavCredential, remove)
		}
	} else {
		err = withLibrary(ctx, true, remove)
	}
	if err != nil {
		return nil, err
	}
	return ids, nil
}
