package main

import "context"

func downloadView(ctx context.Context) (liveDownloads, error) {
	return readLiveDownloads(ctx)
}
