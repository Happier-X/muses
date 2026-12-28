package main

import "muses/mygo-client/internal/preferences"

func downloadPreferencesSnapshot(path string, keys ...string) (preferences.Snapshot, error) {
	return preferences.Load(path, append(keys, "download_queue_v1")...)
}
