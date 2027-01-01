package metadata

import (
	"slices"
	"strconv"
	"strings"
)

// 顺序来自已解码的播放器时间轴，直接查找可避免再次编解码整个数组。
func skipIndex(order []any, current, delta int) int {
	for i, index := range order {
		if integer(index) == current {
			target := (i + delta%len(order) + len(order)) % len(order)
			return integer(order[target])
		}
	}
	return -1
}

// 宿主已解码的数组直接逐项读取，避免再复制一份完整的编号切片。
type queueIDs struct {
	raw   []any
	typed []string
}

func queueItems(raw any) queueIDs {
	switch ids := raw.(type) {
	case []any:
		return queueIDs{raw: ids}
	case []string:
		return queueIDs{typed: ids}
	default:
		return queueIDs{typed: decodedStrings(raw)}
	}
}
func (ids queueIDs) len() int { return len(ids.raw) + len(ids.typed) }
func (ids queueIDs) at(i int) string {
	if ids.typed != nil {
		return ids.typed[i]
	}
	id, _ := ids.raw[i].(string)
	return id
}

func (ids queueIDs) index(target string) int {
	for i := range ids.len() {
		if ids.at(i) == target {
			return i
		}
	}
	return -1
}

func queueChanges(ids queueIDs, existing []any, remove bool) []int {
	known := make(map[string]bool, len(existing))
	for _, id := range existing {
		known[val(id)] = true
	}
	capacity := 0
	if !remove {
		capacity = max(0, ids.len()-len(existing))
	}
	out := make([]int, 0, capacity)
	for i := range ids.len() {
		if known[ids.at(i)] == remove {
			out = append(out, i)
		}
	}
	if remove {
		slices.Reverse(out)
	}
	return out
}

func sessionPlan(m object) any {
	switch m["cmd"] {
	case "selection":
		ids := queueItems(m["items"])
		online := slices.Contains(list(m, "types"), any("ONLINE"))
		additions := []int{}
		index := ids.index(val(m, "id"))
		action := "replace"
		if m["id"] == nil {
			known := list(m, "known")
			additions = queueChanges(ids, known, false)
			switch {
			case len(additions) == 0:
				action = "skip"
			case len(known) > 0:
				action = "append"
			default:
				action = "initialize"
			}
		} else if index < 0 {
			action = "skip"
		}
		return object{"index": index, "online": online, "additions": additions, "append": action == "append", "action": action}
	case "display":
		out := object{"coverUri": m["cover"]}
		for _, k := range []string{"title", "artist", "album"} {
			if v := strings.TrimSpace(val(m, k)); v != "" {
				out[k] = v
			}
		}
		return out
	case "queue":
		ids := queueItems(m["items"])
		index := ids.index(val(m, "id"))
		position := int64(0)
		if index >= 0 {
			position, _ = strconv.ParseInt(val(m, "position"), 10, 64)
		} else if m["restore"] == true && ids.len() > 0 {
			index = 0
		}
		return object{"index": index, "position": max(0, position)}
	case "append", "remove":
		return queueChanges(queueItems(m["items"]), list(m, "known"), m["cmd"] == "remove")
	case "skip":
		return skipIndex(list(m, "order"), integer(m["index"]), integer(m["delta"]))
	case "duration":
		return IsTruncatedAudio(longValue(m["actual"]), longValue(m["expected"]))
	case "headers":
		out := obj(m, "headers")
		for key := range out {
			if strings.EqualFold(key, "User-Agent") {
				return out
			}
		}
		out["User-Agent"] = "LX-Music-Mobile"
		return out
	}
	return nil
}
