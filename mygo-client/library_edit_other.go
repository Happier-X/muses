//go:build !windows

package main

import "context"

// Android 等平台仍由原桥接校验存储授权并更新音源。
func saveLocalSource(ctx context.Context, id, name, path string) (string, error) {
	if path == "" {
		return renameLibrarySource(ctx, id, name)
	}
	var result struct{ Message string }
	err := call(ctx, "/sources/edit-local", map[string]string{"id": id, "name": name, "path": path}, &result)
	return result.Message, err
}
