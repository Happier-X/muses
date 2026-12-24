//go:build !windows

package main

import "context"

func loadPlatformCover(ctx context.Context, id string) ([]byte, error) {
	uri, fallback := resolveCover(ctx, id)
	var data []byte
	if err := call(ctx, "/cover/decode", map[string]string{"songId": id, "uri": uri, "fallback": fallback}, &data); err != nil {
		return nil, err
	}
	return data, nil
}
