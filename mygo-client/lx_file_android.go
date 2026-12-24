package main

import (
	"bytes"
	"context"
)

func pickLxScript(ctx context.Context) (string, error) {
	var result struct{ Bytes []byte }
	err := call(ctx, "/sources/lx-pick", nil, &result)
	if err != nil || result.Bytes == nil {
		return "", err
	}
	return readLxScript(bytes.NewReader(result.Bytes))
}
