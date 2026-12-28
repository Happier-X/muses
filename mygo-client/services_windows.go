package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"muses/mygo-client/internal/contract"
	meta "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/preferences"
)

// 运行中的兼容宿主仍是其 DataStore 的唯一写入方。独立运行时不启动它。
func desktopRoute(path string) bool {
	if strings.HasPrefix(path, "/lyrics?") {
		return true
	}
	switch path {
	case scrapePath, singleReviewPath, "/library/enqueue-untagged", downloadsPath, "/library/download-enqueue", "/sources/lx-runtime", "/sources/lx-stage", "/library/playback-source", "/settings/playback", downloadSettingsPath, lxBuiltinsPath, "/sources/webdav-credential", syncStoragePath, favoriteSelectionPath, "/player/online-tracks", "/library/queue-track":
		return true
	}
	return false
}

func desktopReply(out, value any) error {
	if out == nil || value == nil {
		return nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func desktopCall(ctx context.Context, path string, body, out any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.HasPrefix(path, "/lyrics?") || path == "/sources/lx-runtime" || path == "/sources/lx-stage" || path == "/library/playback-source" {
		return desktopLX(ctx, path, body, out)
	}
	if path == scrapePath || path == singleReviewPath || path == "/library/enqueue-untagged" {
		return nativeScrape.handle(ctx, path, body, out)
	}
	if path == downloadsPath || path == "/library/download-enqueue" {
		if body == nil {
			nativeQueue.Lock()
			err := nativeQueue.init(ctx)
			nativeQueue.Unlock()
			if err != nil {
				return err
			}
			live, err := desktopSnapshot(ctx)
			if err != nil {
				return err
			}
			return desktopReply(out, live)
		}
		args, ok := body.(map[string]string)
		if !ok {
			return invalidDownloadQueue
		}
		return nativeQueue.change(ctx, path, args, out)
	}
	if path == "/player/online-tracks" || path == "/library/queue-track" || path == favoriteSelectionPath {
		return desktopTracks(ctx, path, body, out)
	}
	if path == syncStoragePath {
		return saveDesktopSync(ctx, body.(map[string]any))
	}
	if path == "/sources/webdav-credential" {
		return desktopCredential(ctx, body.(map[string]string))
	}
	changes := preferences.Snapshot{}
	switch path {
	case "/settings/playback":
		args := body.(map[string]any)
		key, _ := args["key"].(string)
		v, err := meta.PlaybackSettingValue(key, fmt.Sprint(args["value"]), false)
		if err != nil {
			return err
		}
		for _, item := range contract.Settings {
			if item.Name == key {
				changes[item.Key] = v
				break
			}
		}
	case lxBuiltinsPath:
		if body == nil {
			v, err := builtinLxStatus(ctx, nil)
			if err != nil {
				return err
			}
			return desktopReply(out, v)
		}
		enabled := body.(map[string]bool)["enabled"]
		changes["builtin_lx_sources_enabled"] = enabled
		if err := desktopReply(out, builtinLxPreferences{Enabled: enabled, Status: "设置已保存"}); err != nil {
			return err
		}
	case downloadSettingsPath:
		args := body.(map[string]string)
		value := args["value"]
		switch args["action"] {
		case "quality":
			if !slices.Contains(playbackQualityKeys, value) {
				return errors.New("不支持的下载音质")
			}
			changes["download_quality"] = value
		case "directory":
			if value != "" && !filepath.IsAbs(value) {
				return errors.New("下载目录无效")
			}
			changes["download_device_directory"] = value
		case "target":
			state, err := readDownloadState(ctx, false)
			if err != nil {
				return err
			}
			label, ok := state.labels[value]
			parts := strings.SplitN(value, ":", 3)
			if !ok || len(parts) != 3 {
				return errors.New("下载目标已失效")
			}
			data, err := json.Marshal(contract.DownloadTarget{Kind: contract.DownloadTargetKind(parts[0]), SourceId: &parts[1], Directory: parts[2], Label: label})
			if err != nil {
				return err
			}
			changes["download_target_v1"] = string(data)
		default:
			return errors.New("不支持的下载设置")
		}
	default:
		return errors.New("未知桌面操作")
	}
	return patchDesktopSettings(ctx, func(string) (preferences.Snapshot, error) { return changes, nil })
}

func patchDesktopSettings(ctx context.Context, update func(string) (preferences.Snapshot, error)) error {
	path := filepath.Join(appDataDirectory(), "muses_settings.preferences_pb")
	engineMu.Lock()
	defer engineMu.Unlock()
	if engineReady(ctx) {
		return errors.New("引擎刚刚启动，请重试")
	}
	unlock, err := lockPlayerFile(ctx, path)
	if err != nil {
		return err
	}
	defer unlock()
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	changes, err := update(path)
	if err != nil || len(changes) == 0 {
		return err
	}
	data, err := preferences.Patch(raw, changes)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return writePlayerBytes(path, data, os.Rename)
}
