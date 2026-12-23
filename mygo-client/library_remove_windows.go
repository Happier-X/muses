package main

import (
	"context"
	"database/sql"
	"errors"
)

// removeLocalSource 删除本地音源及其歌曲并重建派生索引；同时清理本机播放历史。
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
	message := "已移除音源"
	if len(ids) > 0 && removeListeningHistory(ctx, ids) != nil {
		message = "已移除音源，部分历史记录未能清理"
	}
	return ids, message, nil
}
