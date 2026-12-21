package main

import (
	"context"

	"github.com/egoist/mygo"
)

type androidPlayback struct{}

func newPlayback(_ func()) androidPlayback { return androidPlayback{} }

func (androidPlayback) request(ctx context.Context, cmd command, out *state) error {
	return call(ctx, cmd.path, cmd.body, out)
}

func (androidPlayback) finish() {}

func installDesktopControls(*mygo.Window, *screen) {}
