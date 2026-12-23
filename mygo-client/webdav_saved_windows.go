package main

import (
	"context"
	"errors"
	"strings"
)

func listSavedWebDav(ctx context.Context, source webDavSettings, directory string) ([]webDavItem, error) {
	saved, err := loadWebDavSettings(ctx, source.ID)
	if err != nil {
		return nil, err
	}
	root, err := validateWebDavURL(saved.URL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSuffix(saved.URL, "/") != strings.TrimSuffix(source.URL, "/") || saved.Username != source.Username || saved.Username == "" || strings.Contains(saved.Username, ":") {
		return nil, errors.New("服务器或用户名已更改，请重新输入密码")
	}
	dir, err := checkedWebDavPath(directory)
	if err != nil {
		return nil, err
	}
	password, err := sourcePassword(saved.ID)
	if err != nil {
		return nil, err
	}
	defer clear(password)
	return webDavList(ctx, strings.TrimSuffix(buildWebDavURL(root.String(), dir), "/")+"/", saved.Username, string(password))
}

func syncSecret(ctx context.Context) ([]byte, error) { return sourcePassword("muses-data-sync") }
