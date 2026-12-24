package main

import "context"

func savedDavSecret(_ context.Context, source webDavSettings) ([]byte, error) {
	return sourcePassword(source.ID)
}

func syncSecret(ctx context.Context) ([]byte, error) { return sourcePassword("muses-data-sync") }
