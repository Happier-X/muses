package main

import "context"

func readPlaybackSettings(ctx context.Context, out *playbackSettings) error {
	return readLegacyPlaybackSettings(ctx, out)
}
func writePlaybackSetting(ctx context.Context, key string, value any) error {
	return saveHostPlaybackSetting(ctx, key, value)
}

func builtinLxStatus(ctx context.Context, enabled *bool) (builtinLxPreferences, error) {
	return hostBuiltinLxStatus(ctx, enabled)
}

func enqueueAfterScan(ctx context.Context) error {
	return call(ctx, "/library/enqueue-untagged", map[string]any{}, &struct{}{})
}
