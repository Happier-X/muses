package main

import (
	"context"
	"muses/mygo-client/internal/contract"
	"runtime"

	"muses/mygo-client/internal/preferences"
)

func readLegacyPlaybackSettings(ctx context.Context, out *playbackSettings) error {
	cfg, err := platformUpdateConfig(ctx)
	if err != nil {
		return err
	}
	snapshot, err := preferences.Load(cfg.LegacySettings,
		"online_preferred_quality", "mini_player_lyrics_enabled", "cover_content_color_enabled",
		"lyric_translation_enabled", "lyric_romanization_enabled", "audio_focus_enabled",
		"notification_lyrics_enabled", "desktop_lyrics_enabled", "desktop_lyrics_locked",
		"desktop_lyrics_font_size", "desktop_lyrics_color")
	if err != nil {
		return err
	}
	*out = decodePlaybackSettings(snapshot, runtime.GOOS == "android")
	return nil
}

func decodePlaybackSettings(p preferences.Snapshot, android bool) playbackSettings {
	result := playbackSettings{
		Quality: "320k", Android: android,
		MiniLyrics:         p.Bool("mini_player_lyrics_enabled", false),
		CoverContentColor:  p.Bool("cover_content_color_enabled", true),
		Translation:        p.Bool("lyric_translation_enabled", true),
		Romanization:       p.Bool("lyric_romanization_enabled", true),
		AudioFocus:         android && p.Bool("audio_focus_enabled", false),
		NotificationLyrics: android && p.Bool("notification_lyrics_enabled", false),
		DesktopLyrics:      p.Bool("desktop_lyrics_enabled", false),
		DesktopLocked:      p.Bool("desktop_lyrics_locked", false),
		DesktopFontSize:    int(min(int64(40), max(int64(14), p.Long("desktop_lyrics_font_size", 22)))),
		DesktopColor:       uint32(p.Long("desktop_lyrics_color", 0)),
	}
	for _, key := range playbackQualityKeys {
		result.Qualities = append(result.Qualities, playbackQuality{key, downloadQualityLabel(key)})
		if p.String("online_preferred_quality") == key {
			result.Quality = key
		}
	}
	return result
}

var playbackQualityKeys = contract.QualityKeys()

func saveHostPlaybackSetting(ctx context.Context, key string, value any) error {
	return call(ctx, "/settings/playback", map[string]any{"key": key, "value": value}, &struct{}{})
}
