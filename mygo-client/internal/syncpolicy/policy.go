package syncpolicy

import (
	"regexp"
	"slices"
	"unicode/utf16"
)

var Keys = []string{
	"builtin_lx_sources_enabled", "mini_player_lyrics_enabled", "notification_lyrics_enabled",
	"cover_content_color_enabled", "lyric_translation_enabled", "lyric_romanization_enabled",
	"online_preferred_quality", "download_quality",
}

func Valid(key string, v any) bool {
	if !slices.Contains(Keys, key) {
		return false
	}
	if key == "online_preferred_quality" || key == "download_quality" {
		s, ok := v.(string)
		return ok && len(utf16.Encode([]rune(s))) < 100
	}
	_, ok := v.(bool)
	return ok
}

var ScriptID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
