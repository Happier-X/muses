package metadata

import (
	"muses/mygo-client/internal/contract"
	"slices"
	"strconv"
	"strings"
)

var playerSettings = func() map[string]contract.Setting {
	out := map[string]contract.Setting{}
	for _, s := range contract.Settings {
		if s.Name != "" {
			out[s.Name] = s
		}
	}
	return out
}()

func settings(m object) any {
	switch m["cmd"] {
	case "quality":
		key := val(m, "value")
		if !slices.Contains(contract.QualityKeys(), key) {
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
		if !slices.Contains(contract.QualityKeys(), value) {
			return object{"error": "不支持此在线音质"}
		}
		result["value"] = value
	case "desktopFontSize", "desktopColor":
		n, e := strconv.ParseInt(value, 10, 64)
		if key == "desktopFontSize" {
			if e != nil {
				return object{"error": "无效的歌词字号"}
			}
			n = max(int64(item.Min), min(n, int64(item.Max)))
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
