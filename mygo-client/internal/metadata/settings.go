package metadata

import (
	"errors"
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
	value, err := PlaybackSettingValue(val(m, "key"), val(m, "value"), m["android"] == true)
	if err != nil {
		return object{"error": err.Error()}
	}
	return object{"value": value}
}

// PlaybackSettingValue 统一校验宿主与桌面客户端写入的播放设置。
func PlaybackSettingValue(key, value string, android bool) (any, error) {
	item, ok := playerSettings[key]
	if !ok {
		return nil, errors.New("未知的播放设置")
	}
	if item.AndroidOnly != "" && !android {
		return nil, errors.New("此平台不支持" + item.AndroidOnly + "设置")
	}

	switch key {
	case "quality":
		if !slices.Contains(contract.QualityKeys(), value) {
			return nil, errors.New("不支持此在线音质")
		}
		return value, nil
	case "desktopFontSize", "desktopColor":
		n, e := strconv.ParseInt(value, 10, 64)
		if key == "desktopFontSize" {
			if e != nil {
				return nil, errors.New("无效的歌词字号")
			}
			n = max(int64(item.Min), min(n, int64(item.Max)))
		} else if e != nil || n < 0 || n > 0xffffffff {
			return nil, errors.New("无效的歌词颜色")
		}
		return n, nil
	default:
		if !strings.EqualFold(value, "true") && !strings.EqualFold(value, "false") {
			return nil, errors.New("无效的开关状态")
		}
		return strings.EqualFold(value, "true"), nil
	}
}
