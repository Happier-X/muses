package metadata

import (
	"crypto/rand"
	"fmt"
	"muses/mygo-client/internal/contract"
)

// 主机只传任务摘要，音频、歌词和登录信息始终留在原事务内。
func planQueueEdit(m object) any {
	rows := list(m, "queue")
	for _, raw := range rows {
		r := obj(raw)
		status, _ := r["status"].(string)
		r["active"] = contract.DownloadStatus(status).Active()
		r["webdav"] = r["kind"] == "WEBDAV"
	}
	switch m["cmd"] {
	case "favorites":
		favorites := []any{}
		indices := []int{}
		for i, v := range list(m, "favorites") {
			if get(v, "liked") == true {
				favorites = append(favorites, get(v, "track"))
				indices = append(indices, i)
			}
		}
		m["favorites"] = favorites
		selected, ok := favoritePlan(m, rows).([]int)
		if !ok {
			return nil
		}
		plan := obj(m, "plan")
		keep := []int{}
		removed := map[string]bool{}
		for _, id := range list(plan, "remove") {
			removed[val(id)] = true
		}
		for i, r := range rows {
			if !removed[val(r, "id")] {
				keep = append(keep, i)
			}
		}
		accepted := obj(plan, "resume")
		if accepted == nil {
			accepted = object{}
		}
		add := []object{}
		quality := m["quality"]
		if quality == nil {
			quality = "320k"
		}
		for _, index := range selected {
			var b [16]byte
			rand.Read(b[:])
			b[6] = b[6]&15 | 64
			b[8] = b[8]&63 | 128
			id := fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
			accepted[id] = "WAITING"
			add = append(add, object{"id": id, "source": indices[index], "quality": quality})
		}
		return object{"accepted": accepted, "keep": keep, "add": add}
	}
	patches, ok := queueFlow(m).(object)
	if !ok {
		return nil
	}
	accepted := make([]string, 0, len(patches))
	for _, r := range rows {
		id := val(r, "id")
		patch := obj(patches, id)
		if patch == nil {
			continue
		}
		accepted = append(accepted, id)
		switch m["cmd"] {
		case "start":
			patch["clearError"] = true
			if get(r, "kind") == nil {
				patch["target"] = m["target"]
			}
		case "configure":
			patch["target"] = m["target"]
			patch["quality"] = m["quality"]
		}
	}
	return object{"patches": patches, "accepted": accepted}
}

// 文件队列和偏好队列共用调度规则，避免两端对可启动任务的判断不同。
func PlanQueueTransition(request contract.QueueTransition, rows []contract.QueueRow) contract.QueueChanges {
	m := as[object](request)
	m["queue"] = as[[]any](rows)
	return as[contract.QueueChanges](planQueueEdit(m))
}

// 在完整队列仍被文件锁保护时沿用收藏选择、原任务匹配与音质规则。
func PlanQueueFavorites(plan contract.FavoriteBatch, rows []contract.QueueRow, saved []contract.FavoriteSelection, quality *string) *contract.FavoriteEdit {
	bookmarks := make([]contract.QueueBookmark, len(saved))
	for i, item := range saved {
		t := item.Track
		bookmarks[i] = contract.QueueBookmark{Liked: item.Liked, Track: contract.TrackKey{Id: t.Id, Title: t.Title, Artist: t.Artist}}
	}
	m := object{"cmd": "favorites", "plan": as[object](plan), "queue": as[[]any](rows), "favorites": as[[]any](bookmarks)}
	if quality != nil {
		m["quality"] = *quality
	}
	return as[*contract.FavoriteEdit](planQueueEdit(m))
}
