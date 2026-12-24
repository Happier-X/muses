package main

import (
	"encoding/json"
	"testing"
)

func TestFocusNotificationDevice(t *testing.T) {
	for _, tc := range []struct {
		brand, version string
		ok             bool
	}{
		{"Xiaomi", "2.0", true}, {"REDMI", "3.0", true}, {"Poco", "1", true}, {"Xiaomi", "", false}, {"Other", "2.0", false},
	} {
		if supportsFocusNotification(tc.brand, tc.version) != tc.ok {
			t.Error(tc)
		}
	}
}

func TestFocusNotificationTemplates(t *testing.T) {
	if len(focusNotification("", "", true)) != 0 {
		t.Fatal("无文字时不附加通知")
	}
	for _, cover := range []bool{true, false} {
		title := "标题 \"&<>\n🎵"
		artist := "歌手"
		var outer map[string]any
		if err := json.Unmarshal(focusNotification(title, artist, cover), &outer); err != nil {
			t.Fatal(err)
		}
		type obj = map[string]any
		v := outer["param_v2"].(obj)
		base := v["baseInfo"].(obj)
		island := v["param_island"].(obj)
		left := island["bigIslandArea"].(obj)["imageTextInfoLeft"].(obj)
		text := left["textInfo"].(obj)
		if v["protocol"] != float64(1) || v["business"] != "music" || v["enableFloat"] != false || v["updatable"] != true || v["ticker"] != title || base["title"] != title || base["content"] != artist || text["title"] != title || text["content"] != artist {
			t.Fatal(v)
		}
		if cover {
			if v["tickerPic"] != "miui.focus.pic_ticker" || left["picInfo"].(obj)["pic"] != "miui.focus.pic_cover" || island["smallIslandArea"].(obj)["picInfo"].(obj)["pic"] != "miui.focus.pic_cover" {
				t.Fatal(v)
			}
		} else if v["tickerPic"] != nil || left["picInfo"] != nil || island["smallIslandArea"] != nil {
			t.Fatal(v)
		}
	}
}
