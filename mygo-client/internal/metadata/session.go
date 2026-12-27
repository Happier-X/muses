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

func sessionPlan(m object) any {
	ids := as[[]string](m["items"])
	switch m["cmd"] {
	case "selection":
		online := false
		for _, t := range list(m, "types") {
			if t == "ONLINE" {
				online = true
				break
			}
		}
		additions := []int{}
		if m["id"] == nil {
			m["cmd"] = "append"
			additions = sessionPlan(m).([]int)
		}
		index := slices.Index(ids, val(m, "id"))
		action := "replace"
		if m["id"] == nil {
			switch {
			case len(additions) == 0:
				action = "skip"
			case len(list(m, "known")) > 0:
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
		index := slices.Index(ids, val(m, "id"))
		position := int64(0)
		if index >= 0 {
			position, _ = strconv.ParseInt(val(m, "position"), 10, 64)
		} else if m["restore"] == true && len(ids) > 0 {
			index = 0
		}
		return object{"index": index, "position": max(0, position)}
	case "append", "remove":
		known := map[string]bool{}
		for _, id := range list(m, "known") {
			known[val(id)] = true
		}
		out := []int{}
		remove := m["cmd"] == "remove"
		for i, id := range ids {
			if known[id] == remove {
				out = append(out, i)
			}
		}
		if remove {
			slices.Reverse(out)
		}
		return out
	case "skip":
		return skipIndex(list(m, "order"), integer(m["index"]), integer(m["delta"]))
	case "duration":
		actual, _ := strconv.ParseInt(val(m, "actual"), 10, 64)
		expected, _ := strconv.ParseInt(val(m, "expected"), 10, 64)
		return actual > 0 && expected >= 90000 && actual < expected-20000 && float64(actual) < float64(expected)*0.75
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
