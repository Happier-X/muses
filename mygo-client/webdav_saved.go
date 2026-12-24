package main

import (
	"context"
	"errors"
	"strings"
)

func listSavedWebDav(ctx context.Context, source webDavSettings, directory string) ([]webDavItem, error) {
	endpoint, username, password, err := savedFolderAccess(ctx, source, directory)
	if err != nil {
		return nil, err
	}
	defer clear(password)
	return webDavList(ctx, endpoint, username, string(password))
}

func savedFolderAccess(ctx context.Context, source webDavSettings, directory string) (string, string, []byte, error) {
	davCredentials.RLock()
	defer davCredentials.RUnlock()
	saved, err := loadWebDavSettings(ctx, source.ID)
	if err != nil {
		return "", "", nil, err
	}
	root, err := validateWebDavURL(saved.URL)
	if err != nil {
		return "", "", nil, err
	}
	if strings.TrimSuffix(saved.URL, "/") != strings.TrimSuffix(source.URL, "/") || saved.Username != source.Username || saved.Username == "" || strings.Contains(saved.Username, ":") {
		return "", "", nil, errors.New("服务器或用户名已更改，请重新输入密码")
	}
	dir, err := checkedWebDavPath(directory)
	if err != nil {
		return "", "", nil, err
	}
	password, err := savedDavSecret(ctx, saved)
	if err != nil {
		return "", "", nil, err
	}
	return strings.TrimSuffix(buildWebDavURL(root.String(), dir), "/") + "/", saved.Username, password, nil
}
