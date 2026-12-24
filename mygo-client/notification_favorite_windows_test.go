package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

func TestNotificationFavoritesWithoutUI(t *testing.T) {
	db, path := testRoomLibrary(t)
	local = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		t.Fatal("通知不应请求界面或引擎", r.URL)
		return nil, nil
	})}
	if _, err := db.Exec("UPDATE songs SET title='测试歌曲', artist='测试歌手（Example Artist）' WHERE id='z'"); err != nil {
		t.Fatal(err)
	}
	type decision struct {
		Label, Revision       string
		Fixed, Current, Liked bool
		Replace               []int
	}
	check := func(artist string, stored []savedFavorite, fixed, liked bool, indices ...int) {
		t.Helper()
		input := favoriteSnapshot{Revision: "revision", Targets: []song{{ID: "online", Title: "测试歌曲", Artist: artist}}, Saved: stored}
		data, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		var got decision
		if err := json.Unmarshal(notificationFavorite(path, data), &got); err != nil {
			t.Fatal(err)
		}
		if got.Revision != input.Revision || got.Label == "" || got.Fixed != fixed || got.Current != liked || got.Liked == liked || !slices.Equal(got.Replace, indices) {
			t.Fatalf("%q: %+v", artist, got)
		}
	}
	check("Example Artist", []savedFavorite{}, true, true)
	check("其他歌手", []savedFavorite{}, false, false)
	if _, err := db.Exec("UPDATE songs SET missing=1 WHERE id='z'"); err != nil {
		t.Fatal(err)
	}
	check("Example Artist", []savedFavorite{}, false, false)
	stored := []savedFavorite{{ID: "a", Title: "测试歌曲", Artist: "甲、乙", Liked: true}}
	check("甲/乙", stored, false, true, 0)
	check("甲/丙", stored, false, false)
	check("甲", stored, false, false)
	stored = append(stored, savedFavorite{ID: "b", Title: "测试歌曲", Artist: "乙、甲", Liked: false})
	check("甲/乙", stored, false, false, 0, 1)
	bilingual := []savedFavorite{{ID: "a", Title: "测试歌曲", Artist: "测试歌手（Example Artist）", Liked: true}}
	check("Example Artist", bilingual, false, true, 0)
	if len(notificationFavorite(path, []byte("{}"))) != 0 {
		t.Fatal("快照不完整必须禁用按钮")
	}
}
