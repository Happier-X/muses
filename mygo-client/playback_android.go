package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type androidPlayback struct{ queueSnapshot }

func newPlayback(_ func()) *androidPlayback { return &androidPlayback{} }

func (p *androidPlayback) request(ctx context.Context, cmd command, out *state) error {
	if cmd.path == "/player/source-remove" {
		if args, ok := cmd.body.(map[string]string); ok && (args["type"] == "LOCAL" || args["type"] == "WEBDAV") {
			ids, err := removeLibrarySource(ctx, args["id"], args["type"])
			if err != nil {
				return err
			}
			cmd.body = map[string]any{"id": args["id"], "type": args["type"], "songIds": ids}
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer cancel()
			ctx = cleanup
		}
	}
	if cmd.path == "/player/play" {
		q, err := resolvePlaybackQueue(ctx, cmd.body)
		if err != nil {
			return err
		}
		body := map[string]any{"songId": q.ID, "songIds": q.Queue}
		if len(q.Online) > 0 {
			body["online"] = q.onlineByID()
		}
		if args, ok := cmd.body.(map[string]string); ok {
			if args["scope"] == "favorites" {
				body["scope"] = "favorites"
			}
			if shuffle, ok := args["shuffle"]; ok {
				body["shuffle"] = shuffle == "true"
			}
		}
		cmd.body = body
	}
	if err := call(ctx, cmd.path, p.requestBody(cmd.body), out); err != nil {
		return err
	}
	p.accept(out)
	return nil
}

func (androidPlayback) finish() {}

func installDesktopControls(*mygo.Window, *screen) {}

func (v *screen) bindPlatformNavigation() {
	view := ui.Current()
	ctx, cancel := context.WithCancel(v.viewContext)
	ui.OnCleanup(cancel)
	consumeRequest := func() {
		go func() {
			request, stop := context.WithTimeout(ctx, 5*time.Second)
			defer stop()
			var result struct{ Open bool }
			if call(request, "/navigation/playback-settings", nil, &result) == nil && result.Open {
				view.Post(func() {
					if ctx.Err() == nil {
						v.openPlaybackSettings()
					}
				})
			}
		}()
	}
	ui.OnCleanup(mygo.Native("muses").On("openPlaybackSettings", func(_ []byte) { consumeRequest() }))
	view.Post(consumeRequest)
}
