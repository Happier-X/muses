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

func queueChanges(ids []string, existing []any, remove bool) []int {
	known := make(map[string]bool, len(existing))
	for _, id := range existing {
		known[val(id)] = true
	}
	out := []int{}
	for i, id := range ids {
		if known[id] == remove {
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
		ids := decodedStrings(m["items"])
		online := slices.Contains(list(m, "types"), any("ONLINE"))
		additions := []int{}
		index := slices.Index(ids, val(m, "id"))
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
		ids := decodedStrings(m["items"])
		index := slices.Index(ids, val(m, "id"))
		position := int64(0)
		if index >= 0 {
			position, _ = strconv.ParseInt(val(m, "position"), 10, 64)
		} else if m["restore"] == true && len(ids) > 0 {
			index = 0
		}
		return object{"index": index, "position": max(0, position)}
	case "append", "remove":
		return queueChanges(decodedStrings(m["items"]), list(m, "known"), m["cmd"] == "remove")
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
