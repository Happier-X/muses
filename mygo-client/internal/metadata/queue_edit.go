package metadata

import (
	"crypto/rand"
	"fmt"
	"muses/mygo-client/internal/contract"
)

// 主机只传任务摘要，音频、歌词和登录信息始终留在原事务内。
func planQueueEdit(m object) any {
	rows := list(m, "queue")
	switch m["cmd"] {
	case "favorites":
		favorites := make([]any, 0, len(list(m, "favorites")))
		indices := make([]int, 0, cap(favorites))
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
		keep := make([]int, 0, len(rows))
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
	for _, raw := range rows {
		r := obj(raw)
		status, _ := r["status"].(string)
		r["active"] = contract.DownloadStatus(status).Active()
		r["webdav"] = r["kind"] == "WEBDAV"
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
func PlanQueueTransition(req contract.QueueTransition, rows []contract.QueueRow) contract.QueueChanges {
	selected := make(map[string]bool, len(req.Ids))
	for _, id := range req.Ids {
		selected[id] = true
	}
	patches := make(map[string]contract.QueuePatch)
	for i := range rows {
		row := &rows[i]
		targeted := req.Id == nil && req.Cmd == "pause" || req.Id != nil && *req.Id == row.Id
		expected := true
		if req.Expected != nil && *req.Expected != nil {
			value, ok := (*req.Expected)[row.Id]
			expected = ok && value == string(row.Status)
		}
		conditions := queueConditions{
			selected: selected[row.Id], targeted: targeted, expected: expected,
			active: row.Status.Active(), local: row.Local, quality: req.Quality != nil,
		}
		if !conditions.eligible(req.Cmd, string(row.Status)) {
			continue
		}
		patch := contract.QueuePatch{}
		switch req.Cmd {
		case "start":
			patch.ClearError = true
			if row.Kind == nil {
				patch.Target = req.Target
			}
		case "configure":
			patch.Target, patch.Quality = req.Target, req.Quality
		case "pause":
			status := contract.DownloadStatus("PAUSED")
			patch.Status = &status
		case "recover":
			state, message := InterruptedDownload(row.Local, row.Kind != nil && *row.Kind == "WEBDAV")
			status := contract.DownloadStatus(state)
			patch.Status, patch.Error = &status, &message
		}
		patches[row.Id] = patch
	}
	accepted := make([]string, 0, len(patches))
	for i := range rows {
		if _, ok := patches[rows[i].Id]; ok {
			accepted = append(accepted, rows[i].Id)
		}
	}
	return contract.QueueChanges{Patches: patches, Accepted: accepted}
}

// 在完整队列仍被文件锁保护时沿用收藏选择、原任务匹配与音质规则。
func PlanQueueFavorites(plan contract.FavoriteBatch, rows []contract.QueueRow, saved []contract.FavoriteSelection, quality *string) *contract.FavoriteEdit {
	// 只投影判重所需的字段，保留未喜欢项的位置以便回填原收藏下标。
	track := func(id, title string, artist *string) object {
		t := object{"id": id, "title": title}
		if artist != nil {
			t["artist"] = *artist
		}
		return t
	}
	bookmarks := make([]any, len(saved))
	for i, item := range saved {
		if item.Liked {
			t := item.Track
			bookmarks[i] = object{"liked": true, "track": track(t.Id, t.Title, t.Artist)}
		}
	}
	queue := make([]any, len(rows))
	for i, row := range rows {
		queue[i] = object{"id": row.Id, "status": string(row.Status), "track": track(row.Track.Id, row.Track.Title, row.Track.Artist)}
	}
	m := object{"cmd": "favorites", "plan": as[object](plan), "queue": queue, "favorites": bookmarks}
	if quality != nil {
		m["quality"] = *quality
	}
	return as[*contract.FavoriteEdit](planQueueEdit(m))
}
