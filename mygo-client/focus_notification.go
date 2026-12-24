package main

import (
	"encoding/json"
	"strings"
)

func supportsFocusNotification(manufacturer, version string) bool {
	brand := strings.ToLower(manufacturer)
	return strings.TrimSpace(version) != "" && (strings.Contains(brand, "xiaomi") || strings.Contains(brand, "redmi") || strings.Contains(brand, "poco"))
}

// 同时填充焦点通知和超级岛模板。封面未就绪时不产生图片引用。
func focusNotification(title, artist string, cover bool) []byte {
	if title == "" && artist == "" {
		return nil
	}
	type fields = map[string]any
	left := fields{"type": 1, "textInfo": fields{"title": title, "content": artist}}
	island := fields{"business": "music", "islandProperty": 1, "bigIslandArea": fields{"imageTextInfoLeft": left}}
	param := fields{
		"protocol": 1, "business": "music", "enableFloat": false, "updatable": true, "ticker": title,
		"baseInfo": fields{"type": 1, "title": title, "content": artist}, "param_island": island,
	}
	if cover {
		pic := fields{"type": 1, "pic": "miui.focus.pic_cover"}
		left["picInfo"] = pic
		island["smallIslandArea"] = fields{"picInfo": pic}
		param["tickerPic"] = "miui.focus.pic_ticker"
	}
	out, _ := json.Marshal(fields{"param_v2": param})
	return out
}
