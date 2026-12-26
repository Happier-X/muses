//go:build !windows

package main

import "context"

var mobilePreviews previewCache

func loadPlatformCover(ctx context.Context, id string) ([]byte, error) {
	uri, fallback := resolveCover(ctx, id)
	if uri == "" {
		var current struct{ URI string }
		if err := call(ctx, "/cover/current", map[string]string{"songId": id}, &current); err == nil {
			uri = current.URI
		}
		if uri == "" {
			uri = fallback
		}
	}
	var err error
	preview := mobilePreviews.load(ctx, uri, func(raw []byte) []byte {
		var png []byte
		body := map[string]any{"uri": uri}
		if len(raw) > 0 {
			body["data"] = raw
		}
		err = call(ctx, "/cover/system", body, &png)
		return png
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return preview.png, err
}
