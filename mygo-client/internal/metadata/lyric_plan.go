package metadata

import "strings"

func lyricPlan(m object) any {
	switch m["cmd"] {
	case "order":
		return []string{"KW", "TX", "WY", "KG", "MG"}
	case "id":
		if val(m, "ref", "platform") != val(m, "platform") {
			return nil
		}
		var data object
		if decode([]byte(val(m, "ref", "musicInfoJson")), &data) {
			for _, key := range list(m, "fields") {
				v := val(data, val(key))
				if strings.TrimSpace(v) != "" && v != "null" {
					return v
				}
			}
		}
	case "plan":
		if str(m, "title") == "" || str(m, "songId") == "" {
			return []int{}
		}
		// -1 代表逐字歌词库。在线曲目优先尝试自己的平台。
		order := []int{-1}
		native := false
		for i, id := range list(m, "providers") {
			if id == m["platform"] && !native {
				native = true
				order = append([]int{i}, order...)
			} else {
				order = append(order, i)
			}
		}
		return order
	case "hit":
		h := obj(m, "hit")
		if str(h, "text") == "" {
			return nil
		}
		if m["native"] != true {
			h["text"] = str(h, "text")
			t := str(h, "translationText")
			h["translationText"] = nil
			if t != "" {
				h["translationText"] = t
			}
		}
		return h
	case "failure":
		if m["network"] == true || m["reason"] == "NETWORK" {
			return "NETWORK"
		}
		if m["reason"] == "PARSE" && m["empty"] == true {
			return "PARSE"
		}
		return "NO_MATCH"
	case "delays":
		return []int{0, 1500, 3000}
	case "select":
		if m["script"] == "precise" {
			return "script"
		}
		if m["matched"] == "precise" {
			return "matched"
		}
		if m["selected"] != nil {
			return "selected"
		}
		if m["matched"] != nil {
			return "matched"
		}
		return "script"
	}
	return nil
}
