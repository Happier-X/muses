package main

import "context"

// Android 的曲库目录由应用私有文件目录提供，经现有桥接拿到文件路径。
func libraryPath(ctx context.Context) (string, error) {
	var info struct{ Path string }
	if err := call(ctx, "/library/open", nil, &info); err != nil {
		return "", err
	}
	return info.Path, nil
}
