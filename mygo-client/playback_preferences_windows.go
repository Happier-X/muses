package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	settingsmeta "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/preferences"
)

// 只有不参与跨端同步的四项桌面歌词偏好由 Windows 客户端独立保存。
type desktopLyricsPreferences struct {
	Enabled  bool   `json:"enabled"`
	Locked   bool   `json:"locked"`
	FontSize int    `json:"fontSize"`
	Color    uint32 `json:"color"`
}

func desktopLyricsPath() string {
	return filepath.Join(appDataDirectory(), "desktop-lyrics-v1.json")
}

func readPlaybackSettings(ctx context.Context, out *playbackSettings) error {
	if err := readLegacyPlaybackSettings(ctx, out); err != nil {
		return err
	}
	// 单独的歌词文件损坏时保留旧值，不影响其他设置和启动流程。
	_ = loadDesktopLyrics(out)
	return ctx.Err()
}

func loadDesktopLyrics(out *playbackSettings) error {
	raw, err := os.ReadFile(desktopLyricsPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var p desktopLyricsPreferences
	if json.Unmarshal(raw, &p) != nil || p.FontSize < 14 || p.FontSize > 40 {
		return errors.New("桌面歌词设置损坏，已保留原文件")
	}
	out.DesktopLyrics, out.DesktopLocked = p.Enabled, p.Locked
	out.DesktopFontSize, out.DesktopColor = p.FontSize, p.Color
	return nil
}

func writePlaybackSetting(ctx context.Context, key string, value any) error {
	switch key {
	case "desktopLyrics", "desktopLocked", "desktopFontSize", "desktopColor":
	default:
		return saveHostPlaybackSetting(ctx, key, value)
	}
	next, err := settingsmeta.PlaybackSettingValue(key, fmt.Sprint(value), false)
	if err != nil {
		return err
	}
	path := desktopLyricsPath()
	unlock, err := lockPlayerFile(ctx, path)
	if err != nil {
		return err
	}
	defer unlock()
	var old playbackSettings
	if err = readLegacyPlaybackSettings(ctx, &old); err != nil {
		return err
	}
	if err = loadDesktopLyrics(&old); err != nil {
		return err
	}
	p := desktopLyricsPreferences{old.DesktopLyrics, old.DesktopLocked, old.DesktopFontSize, old.DesktopColor}
	switch key {
	case "desktopLyrics":
		p.Enabled = next.(bool)
	case "desktopLocked":
		p.Locked = next.(bool)
	case "desktopFontSize":
		p.FontSize = int(next.(int64))
	case "desktopColor":
		p.Color = uint32(next.(int64))
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return writePlayerFile(path, p)
}

// 只读状态不拉起引擎。正在运行时补充内置音源的实时更新进度。
func builtinLxStatus(ctx context.Context, enabled *bool) (builtinLxPreferences, error) {
	if enabled != nil {
		return hostBuiltinLxStatus(ctx, enabled)
	}
	const key = "builtin_lx_sources_enabled"
	p, err := preferences.Load(filepath.Join(appDataDirectory(), "muses_settings.preferences_pb"), key)
	if err != nil {
		return builtinLxPreferences{}, err
	}
	data := builtinLxPreferences{Enabled: p.Bool(key, true), Status: "使用在线音源时检查更新"}
	if e, err := readEndpoint(); err == nil {
		probe, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		var live builtinLxPreferences
		if e.request(probe, local, lxBuiltinsPath, nil, &live) == nil {
			return live, nil
		}
	}
	return data, ctx.Err()
}

// 宿主只在启用自动刮削时有工作要做，默认关闭时扫描完成无需启动 JVM。
func enqueueAfterScan(ctx context.Context) error {
	const key = "auto_scrape_enabled"
	p, err := preferences.Load(filepath.Join(appDataDirectory(), "muses_settings.preferences_pb"), key)
	if err == nil && !p.Bool(key, false) {
		return ctx.Err()
	}
	return call(ctx, "/library/enqueue-untagged", map[string]any{}, &struct{}{})
}
