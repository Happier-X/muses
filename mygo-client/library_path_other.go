//go:build !windows && !android

package main

import "context"

func libraryPath(ctx context.Context) (string, error) {
	var info struct{ Path string }
	if err := call(ctx, "/library/open", nil, &info); err != nil {
		return "", err
	}
	return info.Path, nil
}
