package metadata

import (
	"slices"
	"strconv"
	"strings"
)

func sessionPlan(m object) any {
	ids := as[[]string](m["items"])
	switch m["cmd"] {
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
		order := as[[]int](m["order"])
		i := slices.Index(order, integer(m["index"]))
		if i < 0 {
			return -1
		}
		return order[(i+integer(m["delta"])+len(order))%len(order)]
	case "remap":
		from, to := obj(m, "original"), obj(m, "resolved")
		if from["platform"] == to["platform"] && from["musicInfoJson"] == to["musicInfoJson"] {
			return []string{}
		}
		out := []string{}
		for id, path := range obj(m, "paths") {
			current := parseURI(val(path))
			if current != nil && current["platform"] == from["platform"] && current["musicInfoJson"] == from["musicInfoJson"] && current["sourceId"] == from["sourceId"] && current["quality"] == from["quality"] {
				out = append(out, id)
			}
		}
		return out
	case "keys":
		out := []string{}
		for _, path := range list(m, "paths") {
			if ref := parseURI(val(path)); ref != nil {
				out = append(out, TrackURI(val(ref, "platform"), val(ref, "musicInfoJson"), val(ref, "sourceId"), val(ref, "quality")))
			}
		}
		return out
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
