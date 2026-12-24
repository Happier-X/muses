package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func loadPlatformCover(ctx context.Context, id string) ([]byte, error) {
	uri, fallback := resolveCover(ctx, id)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if uri == "" {
		uri = fallback
	}
	if strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://") {
		return catalogMedia(ctx, uri, true, 0), ctx.Err()
	}
	path := localCoverPath(uri)
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return data, err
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
