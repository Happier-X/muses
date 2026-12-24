package metadata

import "muses/mygo-client/internal/contract"

func reviewSession(m object) any {
	switch m["cmd"] {
	case "permit":
		allow := false
		switch m["intent"] {
		case "search":
			allow = m["phase"] != "writing" && str(m, "title") != ""
		case "retry":
			allow = m["phase"] == "review" && m["retry"] != true && integer(m["failures"]) > 0
		}
		return allow
	case "probe":
		if m["phase"] == "writing" || m["phase"] == "searching" || m["retry"] == true {
			return nil
		}
		m["cmd"] = "query"
		q := reviewSession(m).(contract.EditCloudMetaQuery)
		return reviewLifecycle(object{"cmd": "diagnose", "id": q.SongId, "keyword": m["keyword"], "duration": q.DurationSec})
	case "queue":
		ids := []any{}
		if m["operation"] != "cancel" {
			for _, id := range list(m, "items") {
				if m["operation"] == "start" || id != m["id"] {
					ids = append(ids, id)
				}
			}
		}
		out := object{"items": ids}
		if len(ids) > 0 {
			out["next"] = ids[0]
		}
		return out
	case "input":
		keyword, sources := obj(m, "keyword"), obj(m, "sources")
		switch field := val(m, "field"); field {
		case "title", "artist", "album":
			keyword[field] = m["value"]
		case "metadata", "lyrics":
			sources[field] = m["value"]
		}
		return object{"keyword": keyword, "sources": sources}
	case "seed":
		return object{"title": val(m, "title"), "artist": val(m, "artist"), "album": val(m, "album")}
	case "begin":
		if m["busy"] == true || m["retry"] == true {
			return nil
		}
		if integer(m["texts"])+integer(m["lyrics"]) == 0 {
			return object{"error": "没有可供 AI 比较的歌曲信息或歌词候选"}
		}
		return object{"sequence": integer(m["sequence"]) + 1}
	case "complete":
		if m["sequence"] != m["expected"] {
			return nil
		}
		if m["current"] != true {
			return object{"idle": true}
		}
		if m["decision"] == nil {
			if m["error"] != nil {
				return object{"error": m["error"]}
			}
			return object{"error": "AI 匹配失败，原选择已保留"}
		}
		out := object{"ready": true, "decision": m["decision"]}
		if state := obj(m, "state"); state != nil {
			next := reviewFlow(object{"cmd": "ai", "decision": m["decision"], "state": state}, "review")
			if next == nil {
				next = state
			}
			out["review"] = next
		}
		return out
	case "retry":
		if m["busy"] == true {
			return false
		}
		for _, d := range []string{"text", "cover", "lyrics"} {
			if len(list(m, d)) > 0 {
				return true
			}
		}
		return false
	case "query":
		q := contract.EditCloudMetaQuery{SongId: val(m, "id"), Title: val(m, "keyword", "title")}
		artist, album := val(m, "keyword", "artist"), val(m, "keyword", "album")
		q.Artist, q.Album = &artist, &album
		if ms := longValue(m["ms"]); ms > 0 {
			sec := float64(ms) / 1000
			q.DurationSec = &sec
		} else if sec := longValue(m["seconds"]); sec > 0 {
			n := float64(sec)
			q.DurationSec = &n
		}
		return q
	case "results":
		result := obj(m, "result")
		if current := obj(m, "current"); current != nil {
			for _, key := range []string{"text", "cover", "lyrics"} {
				current[key] = result[key]
			}
			current["retryingFailures"] = false
			return object{"review": current}
		}
		m["cmd"] = "search"
		decision := obj(reviewLifecycle(m))
		if decision["error"] != nil {
			return decision
		}
		result["song"] = m["song"]
		result["sources"] = m["sources"]
		result["nextSongId"] = m["next"]
		result["keyword"] = decision["keyword"]
		return object{"review": reviewFlow(object{"cmd": "init", "state": result}, "review")}
	case "available":
		return batchAvailable(obj(m, "row"))
	}
	return nil
}
