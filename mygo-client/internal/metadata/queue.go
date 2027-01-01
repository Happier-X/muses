package metadata

import (
	"muses/mygo-client/internal/contract"
	"slices"
	"strconv"
)

// InterruptedDownload 让离线展示与引擎启动时的实际恢复使用相同规则。
func InterruptedDownload(local, webdav bool) (string, string) {
	if !local {
		return "PAUSED", "上次下载已中断，点击继续"
	}
	const retained = "本地文件已保留，点击继续"
	if webdav {
		return "PENDING_UPLOAD", retained
	}
	return "PAUSED", retained
}

// 文件队列和宿主消息共用状态判断。预期状态缺失时不能启动旧任务。
type queueConditions struct {
	selected, targeted, expected bool
	active, local, quality       bool
}

func (c queueConditions) eligible(cmd, status string) bool {
	switch cmd {
	case "start":
		return c.selected && !c.active && status != "COMPLETED" && c.expected
	case "pause":
		return c.targeted && status != "COMPLETED" && status != "FAILED" && status != "PENDING_UPLOAD"
	case "recover":
		return c.active
	case "configure":
		return c.targeted && !c.selected && !c.active && status != "COMPLETED" && (!c.quality || !c.local)
	}
	return false
}

func queueFlow(m object) any {
	rows := list(m, "queue")
	cmd := val(m, "cmd")
	switch cmd {
	case "duplicate":
		ids := list(m, "existing")
		return object{"id": m["id"], "title": m["title"], "quality": m["quality"], "count": len(ids), "songIds": ids[:min(len(ids), contract.DuplicatePreviewLimit)]}
	case "downloadPreference":
		switch m["setting"] {
		case nil, "target":
			return ""
		case "quality":
			if !slices.Contains(contract.QualityKeys(), val(m, "value")) {
				return "无效的下载音质"
			}
		case "directory":
			if m["value"] != "" && m["absolute"] != true {
				return "请选择有效的下载目录"
			}
		default:
			return "未知的下载设置"
		}
		return ""
	case "onlineFavorites":
		// 同一编号存在多次保存时，保留最后一条可解析的在线引用。
		result := map[string]int32{}
		for i, v := range list(m, "references") {
			if id := at(m, i, "ids"); id != nil && parseURI(val(v)) != nil {
				result[val(id)] = int32(i)
			}
		}
		return result
	case "favoriteSelection":
		saved := []object{}
		for _, v := range list(m, "saved") {
			row := obj(v, "track")
			if row == nil {
				return nil
			}
			row["liked"] = get(v, "liked")
			saved = append(saved, row)
		}
		out := object{"targets": m["targets"], "saved": saved}
		if len(list(m, "targets")) == 1 {
			out["revision"] = m["revision"]
		}
		return out
	case "commitFavorite":
		body := obj(m, "request")
		if m["revision"] != body["revision"] {
			return contract.FavoriteCommit{}
		}
		liked, ok := body["liked"].(bool)
		if !ok || list(body, "replace") == nil {
			return nil
		}
		keep := queueFlow(object{"cmd": "replace", "count": m["count"], "replace": body["replace"]})
		if keep == nil {
			return nil
		}
		return contract.FavoriteCommit{Committed: true, Keep: as[[]int32](keep), Liked: liked}
	case "favorites":
		return favoritePlan(m, rows)
	case "replace":
		drop := map[int]bool{}
		n := integer(m["count"])
		for _, v := range list(m, "replace") {
			i, e := strconv.Atoi(val(v))
			if e != nil || i < 0 || i >= n {
				return nil
			}
			drop[i] = true
		}
		keep := []int{}
		for i := range n {
			if !drop[i] {
				keep = append(keep, i)
			}
		}
		return keep
	case "enqueue":
		if m["status"] != nil {
			if m["status"] != "COMPLETED" {
				return "歌曲已在下载队列中"
			}
			rank := func(key string) int {
				for i, q := range contract.Qualities {
					if q.Key == key {
						return i + 1
					}
				}
				return 0
			}
			if m["exists"] == true && rank(val(m, "quality")) <= rank(val(m, "previous")) {
				return "这首歌已经下载过了"
			}
		}
		return nil
	}
	ids := map[string]bool{}
	for _, v := range list(m, "ids") {
		ids[val(v)] = true
	}
	patches := object{}
	for _, item := range rows {
		id, status := val(item, "id"), val(item, "status")
		active := get(item, "active") == true
		targeted := m["id"] == id || cmd == "pause" && m["id"] == nil
		expected := m["expected"] == nil || get(m, "expected", id) == status
		conditions := queueConditions{
			selected: ids[id], targeted: targeted, expected: expected,
			active: active, local: get(item, "local") == true, quality: m["quality"] != nil,
		}
		if !conditions.eligible(cmd, status) {
			continue
		}
		switch cmd {
		case "start", "configure":
			patches[id] = object{}
		case "pause":
			patches[id] = object{"status": "PAUSED"}
		case "recover":
			state, message := InterruptedDownload(get(item, "local") == true, get(item, "webdav") == true)
			patches[id] = object{"status": state, "error": message}
		}
	}
	return patches
}

// 返回索引，音频引用和歌词留在原事务中，避免整库经过桥接。
func favoritePlan(m object, rows []any) any {
	plan := obj(m, "plan")
	expected := list(plan, "queue")
	if len(expected) != len(rows) {
		return nil
	}
	tasks := make(map[string]any, len(rows))
	for i, r := range rows {
		id := val(r, "id")
		if expected[i] != id {
			return nil
		}
		tasks[id] = r
	}
	favorites := list(m, "favorites")
	saved := make(map[string]int, len(favorites))
	for i, t := range favorites {
		saved[val(t, "id")] = i
	}
	selected := list(plan, "selected")
	chosen := make(map[string]bool, len(selected))
	for _, k := range selected {
		id := val(k)
		if _, ok := saved[id]; !ok {
			return nil
		}
		chosen[id] = true
	}
	// 同编号直接命中。只有跨平台匹配才为选中的收藏建立一次歌名索引。
	var byTitle map[string][]string
	matches := func(id string) bool {
		track := get(tasks[id], "track")
		if chosen[val(track, "id")] {
			return true
		}
		title := SongIdentity(val(track, "title"))
		if title == "" {
			return false
		}
		if byTitle == nil {
			byTitle = make(map[string][]string, len(chosen))
			for key := range chosen {
				item := favorites[saved[key]]
				name := SongIdentity(val(item, "title"))
				byTitle[name] = append(byTitle[name], val(item, "artist"))
			}
		}
		artist := val(track, "artist")
		for _, other := range byTitle[title] {
			if SameArtists(artist, other) {
				return true
			}
		}
		return false
	}
	for id, status := range obj(plan, "resume") {
		if tasks[id] == nil || get(tasks[id], "status") != status || !matches(id) {
			return nil
		}
	}
	remove := list(plan, "remove")
	removed := make(map[string]bool, len(remove))
	for _, k := range remove {
		if get(tasks[val(k)], "status") != "COMPLETED" || !matches(val(k)) {
			return nil
		}
		if id, ok := k.(string); ok {
			removed[id] = true
		}
	}
	keep := make(map[string]bool, len(tasks))
	for id, r := range tasks {
		if !removed[id] {
			keep[val(r, "track", "id")] = true
		}
	}
	add := list(plan, "add")
	indices := make([]int, 0, len(add))
	added := make(map[int]bool, len(add))
	for _, key := range add {
		id := val(key)
		if !chosen[id] || keep[id] {
			return nil
		}
		if i := saved[id]; !added[i] {
			added[i] = true
			indices = append(indices, i)
		}
	}
	return indices
}
