package main

import "context"

func removeLocalSource(ctx context.Context, id string) ([]string, string, error) {
	return removeDesktopSource(ctx, id, "LOCAL")
}

func removeDesktopSource(ctx context.Context, id, kind string) ([]string, string, error) {
	ids, err := removeLibrarySource(ctx, id, kind)
	if err != nil {
		return nil, "", err
	}
	message := "已移除音源"
	if len(ids) > 0 && removeListeningHistory(ctx, ids) != nil {
		message = "已移除音源，部分历史记录未能清理"
	}
	return ids, message, nil
}
