package main

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// loadCover 优先读取本地曲库已缓存的封面文件，其它来源仍交给原服务解析。
func loadPlatformCover(ctx context.Context, id string) ([]byte, error) {
	if id != "" && !strings.HasPrefix(id, "download:") {
		var row songRow
		var found bool
		err := withLibrary(ctx, false, func(tx *sql.Tx) error {
			var err error
			row, found, err = loadSongRow(ctx, tx, id)
			return err
		})
		if err == nil && found && !row.Missing && (row.SourceType == "LOCAL" || row.SourceType == "WEBDAV") {
			uri := strings.TrimSpace(nullText(row.CoverURI))
			if uri == "" {
				var err error
				uri, err = listeningCover(ctx, id)
				if err == nil && uri == "" {
					return nil, nil
				}
			}
			if uri != "" {
				if path := localCoverPath(uri); path != "" {
					if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
						return data, nil
					}
				}
			}
		}
	}
	var data []byte
	if err := media(ctx, "/cover", id, &data); err != nil {
		return nil, err
	}
	return data, nil
}

func localCoverPath(uri string) string {
	if strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://") || strings.HasPrefix(uri, "content://") {
		return ""
	}
	if strings.HasPrefix(uri, "file://") {
		path := strings.TrimPrefix(uri, "file://")
		if unescaped, err := url.PathUnescape(path); err == nil {
			path = unescaped
		}
		if len(path) >= 3 && path[0] == '/' && path[2] == ':' {
			path = path[1:]
		}
		return filepath.FromSlash(path)
	}
	return uri
}
