package main

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

// 由宿主使用已存凭据列出一层目录。只传相对目录，不跟随响应中的外部地址。
func listSavedWebDav(ctx context.Context, source webDavSettings, directory string) ([]webDavItem, error) {
	base, err := validateWebDavURL(source.URL)
	if err != nil {
		return nil, err
	}
	dir, err := checkedWebDavPath(directory)
	if err != nil {
		return nil, err
	}
	endpoint, err := url.Parse(strings.TrimSuffix(buildWebDavURL(base.String(), dir), "/") + "/")
	if err != nil {
		return nil, err
	}
	args := map[string]string{"id": source.ID, "url": source.URL, "username": source.Username, "path": dir}
	var response struct {
		Items []struct {
			Href, LegacyURL string
			IsDirectory     bool
		}
	}
	if err := call(ctx, "/sources/webdav-list", args, &response); err != nil {
		return nil, err
	}
	if response.Items == nil {
		return nil, errors.New("WebDAV 目录响应不完整")
	}
	items := make([]webDavItem, 0, len(response.Items))
	for _, entry := range response.Items {
		item, ok := resolveDavItem(endpoint, entry.Href, entry.IsDirectory)
		if !ok {
			continue
		}
		item.LegacyURL = entry.LegacyURL
		items = append(items, item)
	}
	return items, nil
}

func syncSecret(ctx context.Context) ([]byte, error) {
	var out struct{ Password string }
	err := call(ctx, "/settings/sync-secret", nil, &out)
	return []byte(out.Password), err
}
