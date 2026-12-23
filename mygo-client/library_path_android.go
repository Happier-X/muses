package main

import "context"

// 由系统提供私有目录，建库和版本迁移与桌面端共用。
func libraryPath(ctx context.Context) (string, error) {
	var info struct{ Path string }
	if err := call(ctx, "/library/path", nil, &info); err != nil {
		return "", err
	}
	if err := ensureLibraryDatabase(ctx, info.Path); err != nil {
		return "", err
	}
	if err := call(ctx, "/library/ready", nil, &struct{}{}); err != nil {
		return "", err
	}
	return info.Path, nil
}
