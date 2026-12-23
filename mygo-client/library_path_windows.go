package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

func appDataDirectory() string {
	base := strings.TrimSpace(os.Getenv("APPDATA"))
	if base != "" {
		return filepath.Join(base, "muses")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".muses")
}

// localCacheDirectory 与旧版 PlatformDirs.cacheDir 一致：优先 %LOCALAPPDATA%/muses/cache。
func localCacheDirectory() string {
	if base := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); base != "" {
		return filepath.Join(base, "muses", "cache")
	}
	return filepath.Join(appDataDirectory(), "cache")
}

// Windows 的曲库目录与旧版 PlatformDirs 一致：%APPDATA%/muses，缺失时回退到 ~/.muses。
func libraryPath(ctx context.Context) (string, error) {
	directory := appDataDirectory()
	path := filepath.Join(directory, "muses.db")
	if err := ensureLibraryDatabase(ctx, path); err != nil {
		return "", err
	}
	return path, nil
}
