package main

import "context"

func displayOnlineTracks(ctx context.Context, ids []string) ([]savedOnlineSong, error) {
	return activeOnlineTracks(ctx, ids)
}

func completeQueueTracks(_ context.Context, _ []string, _ map[string]song, sessionErr error) error {
	return sessionErr
}
