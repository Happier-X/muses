package main

import (
	"context"
	"database/sql"
	"muses/mygo-client/internal/lyric"
	"strings"
)

// 已入库文本只读曲库。在线会话与旧版库缺失的条目仍可向音源请求。
func loadLyricDocument(ctx context.Context, id string, doc *lyrics) error {
	var raw, format sql.NullString
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT lyrics, lyricsFormat FROM songs WHERE id=?", id).Scan(&raw, &format)
	})
	if err == nil {
		*doc = lyrics{Text: raw.String, Format: strings.ToLower(format.String)}
		doc.Lines = storedLyrics(doc.Text, doc.Format)
		if len(doc.Lines) > 0 || !strings.HasPrefix(id, "online:") {
			return nil
		}
	}
	if !strings.HasPrefix(id, "online:") {
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return media(ctx, "/lyrics", id, doc)
}

func storedLyrics(raw, format string) []lyricLine { return lyric.Parse(raw, format) }
