//go:build !windows

package main

import "context"

func loadPlatformCover(ctx context.Context, id string) ([]byte, error) {
	var data []byte
	if err := media(ctx, "/cover", id, &data); err != nil {
		return nil, err
	}
	return data, nil
}
