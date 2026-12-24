package main

import (
	"context"
	"errors"
)

func savedDavSecret(ctx context.Context, source webDavSettings) ([]byte, error) {
	var out struct{ Password string }
	args := map[string]string{"id": source.ID, "url": source.URL, "username": source.Username}
	if err := call(ctx, "/sources/webdav-secret", args, &out); err != nil {
		return nil, err
	}
	if out.Password == "" {
		return nil, errors.New("WebDAV 密码不存在，请重新输入")
	}
	return []byte(out.Password), nil
}

func syncSecret(ctx context.Context) ([]byte, error) {
	var out struct{ Password string }
	err := call(ctx, "/settings/sync-secret", nil, &out)
	return []byte(out.Password), err
}
