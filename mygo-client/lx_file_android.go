package main

import "context"

func pickLxScript(ctx context.Context) (string, error) {
	var result struct{ Script string }
	err := call(ctx, "/sources/lx-pick", nil, &result)
	return result.Script, err
}
