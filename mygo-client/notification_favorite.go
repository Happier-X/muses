package main

import (
	"context"
	"encoding/json"
	"time"
)

// 通知服务可能在界面销毁后运行，直接使用服务传入的数据库路径，避免回调 Activity。
func notificationFavorite(path string, data []byte) []byte {
	var snapshot favoriteSnapshot
	if json.Unmarshal(data, &snapshot) != nil || snapshot.Revision == "" || len(snapshot.Targets) != 1 || snapshot.Targets[0].ID == "" || snapshot.Saved == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	fixed, err := fixedFavoritesFile(ctx, path)
	if err != nil {
		return nil
	}
	state, replace := indexSelections(snapshot.Saved).decision(fixed, snapshot.Targets[0])
	label := "标记我喜欢"
	if state.Fixed {
		label = "曲库歌曲已喜欢"
	} else if state.Liked {
		label = "取消我喜欢"
	}
	out, _ := json.Marshal(map[string]any{
		"label": label, "current": state.Liked, "fixed": state.Fixed,
		"revision": snapshot.Revision, "liked": !state.Liked, "replace": replace,
	})
	return out
}
