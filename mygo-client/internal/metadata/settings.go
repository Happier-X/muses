package metadata

import (
	"slices"
	"strconv"
	"strings"
)

// 保留旧 DataStore 键名。播放设置只接受此表中声明的项目。
type setting struct {
	Key         string `json:"key"`
	Default     any    `json:"default"`
	AndroidOnly string `json:"-"`
}

var playerSettings = map[string]setting{
	"quality":            {"online_preferred_quality", "320k", ""},
	"miniLyrics":         {"mini_player_lyrics_enabled", false, ""},
	"translation":        {"lyric_translation_enabled", true, ""},
	"romanization":       {"lyric_romanization_enabled", true, ""},
	"coverContentColor":  {"cover_content_color_enabled", true, ""},
	"notificationLyrics": {"notification_lyrics_enabled", false, "通知栏歌词"},
	"audioFocus":         {"audio_focus_enabled", false, "音频焦点"},
	"desktopLyrics":      {"desktop_lyrics_enabled", false, ""},
	"desktopLocked":      {"desktop_lyrics_locked", false, ""},
	"desktopFontSize":    {"desktop_lyrics_font_size", 22, ""},
	"desktopColor":       {"desktop_lyrics_color", 0, ""},
}

func settings(m object) any {
	switch m["cmd"] {
	case "schema":
		out := map[string]setting{}
		for k, v := range playerSettings {
			out[k] = v
		}
		for key, v := range (object{"auto_scrape_enabled": false, "last_scan_timestamp": 0, "builtin_lx_sources_enabled": true,
			"ai_service_name": "", "ai_model": "", "ai_base_url": "", "ai_daily_recommend": "", "download_quality": "320k", "download_device_directory": ""}) {
			out[key] = setting{key, v, ""}
		}
		return out
	case "quality":
		key := val(m, "value")
		if !slices.Contains(as[[]string](m["keys"]), key) {
			key = "320k"
		}
		return key
	case "apply":
		out := map[string]string{}
		for id, v := range obj(m, "paths") {
			t := parseURI(val(v))
			if t != nil && t["quality"] != m["quality"] {
				out[id] = TrackURI(val(t, "platform"), val(t, "musicInfoJson"), val(t, "sourceId"), val(m, "quality"))
			}
		}
		return out
	}
	key := val(m, "key")
	item, ok := playerSettings[key]
	if !ok {
		return object{"error": "未知的播放设置"}
	}
	if item.AndroidOnly != "" && m["android"] != true {
		return object{"error": "此平台不支持" + item.AndroidOnly + "设置"}
	}
	value := val(m, "value")
	result := object{}
	switch key {
	case "quality":
		if !slices.Contains(as[[]string](m["keys"]), value) {
			return object{"error": "不支持此在线音质"}
		}
		result["value"] = value
	case "desktopFontSize", "desktopColor":
		n, e := strconv.ParseInt(value, 10, 64)
		if key == "desktopFontSize" {
			if e != nil {
				return object{"error": "无效的歌词字号"}
			}
			n = max(14, min(n, 40))
		} else if e != nil || n < 0 || n > 0xffffffff {
			return object{"error": "无效的歌词颜色"}
		}
		result["value"] = n
	default:
		if !strings.EqualFold(value, "true") && !strings.EqualFold(value, "false") {
			return object{"error": "无效的开关状态"}
		}
		result["value"] = strings.EqualFold(value, "true")
	}
	return result
}
