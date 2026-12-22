package main

import (
	"context"
	"sync"

	"muses/mygo-client/internal/updater"
)

var updateMu sync.Mutex
var activeUpdater *updater.Service

func appUpdater(ctx context.Context) (*updater.Service, error) {
	updateMu.Lock()
	defer updateMu.Unlock()
	if activeUpdater != nil {
		return activeUpdater, nil
	}
	config, err := platformUpdateConfig(ctx)
	if err != nil {
		return nil, err
	}
	activeUpdater, err = updater.New(config)
	return activeUpdater, err
}

func updateInfo(ctx context.Context) (appUpdateInfo, error) {
	s, err := appUpdater(ctx)
	if err != nil {
		return appUpdateInfo{}, err
	}
	return s.Info(), nil
}

func updateCheck(ctx context.Context, startup bool) (appUpdateInfo, error) {
	s, err := appUpdater(ctx)
	if err != nil {
		return appUpdateInfo{}, err
	}
	return s.Check(ctx, startup)
}

func updateSetAuto(ctx context.Context, enabled bool) (appUpdateInfo, error) {
	s, err := appUpdater(ctx)
	if err != nil {
		return appUpdateInfo{}, err
	}
	return s.SetAuto(enabled)
}

func updateDownload(ctx context.Context, action, tag string) (updateDownloadProgress, error) {
	s, err := appUpdater(ctx)
	if err != nil {
		return updateDownloadProgress{}, err
	}
	return s.Download(action, tag)
}

func updateInstall(ctx context.Context, tag string) (updateDownloadProgress, error) {
	s, err := appUpdater(ctx)
	if err != nil {
		return updateDownloadProgress{}, err
	}
	return s.Install(ctx, tag, false, func(path, digest string) (string, error) {
		return platformInstallUpdate(ctx, path, digest)
	})
}
