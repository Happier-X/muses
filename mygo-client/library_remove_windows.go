package main

import (
	"context"
	"database/sql"
	"errors"
)

// removeLocalSource 删除本地音源及其歌曲并重建派生索引；历史清理仍调用原服务。
func removeLocalSource(ctx context.Context, id string) ([]string, string, error) {
	ids := make([]string, 0)
	err := withLibrary(ctx, true, func(tx *sql.Tx) error {
		var sourceType string
		err := tx.QueryRowContext(ctx, "SELECT type FROM sources WHERE id=?", id).Scan(&sourceType)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && sourceType != "LOCAL") {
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
	})
	if err != nil {
		return nil, "", err
	}
	cleaned := true
	if len(ids) > 0 {
		cleaned = false
		var response struct{ Cleaned bool }
		if err := call(ctx, "/library/remove-history", map[string]any{"songIds": ids}, &response); err == nil {
			cleaned = response.Cleaned
		}
	}
	message := "已移除音源"
	if !cleaned {
		message = "已移除音源，部分历史记录未能清理"
	}
	return ids, message, nil
}
