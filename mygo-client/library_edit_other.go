//go:build !windows

package main

import "context"

// 系统核验持久授权，Go 在写事务中检查目录重叠并保存。
func saveLocalSource(ctx context.Context, id, name, path string) (string, error) {
	if path == "" {
		return renameLibrarySource(ctx, id, name)
	}
	dir, err := mediaDirectory(path)
	if err != nil {
		return "", err
	}
	if err := call(ctx, "/sources/check-local-directory", map[string]string{"path": dir}, &struct{}{}); err != nil {
		return "", err
	}
	return editMediaFolder(ctx, id, name, dir)
}
