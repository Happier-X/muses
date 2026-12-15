package main

import (
	"context"
	"github.com/egoist/mygo"
)

func call(ctx context.Context, path string, body, out any) error {
	if body == nil {
		body = struct{}{}
	}
	return mygo.Native("muses").Call(ctx, path, body, out)
}
