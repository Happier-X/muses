package metadata

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
)

func distinctRows(rows []any) []any {
	seen := map[string]bool{}
	out := []any{}
	for _, row := range rows {
		data, _ := json.Marshal(row)
		if !seen[string(data)] {
			seen[string(data)] = true
			out = append(out, row)
		}
	}
	return out
}

// 重试时按歌词的原始字段去重，避免用整份歌词和译文重新编码 JSON 键。
// 未知结构仍按完整记录比较，兼容旧宿主和扩展字段。
func distinctLyrics(rows []any) []any {
	type key struct {
		text, format, source string
		translation          any
		present              bool
	}
	seen := make(map[key]bool, len(rows))
	out := make([]any, 0, len(rows))
	for _, v := range rows {
		row := obj(v)
		text, t := row["text"].(string)
		format, f := row["format"].(string)
		source, s := row["source"].(string)
		raw, present := row["translationText"]
		_, translated := raw.(string)
		if !t || !f || !s || raw != nil && !translated || len(row) > 4 || len(row) == 4 && !present {
			return distinctRows(rows)
		}
		k := key{text, format, source, raw, present}
		if !seen[k] {
			seen[k] = true
			out = append(out, v)
		}
	}
	return out
}

func discover(m object) any {
	switch m["cmd"] {
	case "query":
		q := obj(m, "query")
		q["songId"], q["title"] = str(q, "songId"), str(q, "title")
		if q["songId"] == "" || q["title"] == "" {
			return nil
		}
		for _, k := range []string{"artist", "album"} {
			if s := str(q, k); s != "" {
				q[k] = s
			} else {
				q[k] = nil
			}
		}
		return q
	case "navigation":
		ids := []string{}
		for _, id := range strings.Split(val(m, "queue"), ",") {
			if s := strings.TrimSpace(id); s != "" {
				ids = append(ids, s)
			}
		}
		return ids
	case "diagnostic":
		status := val(m, "status")
		if status != "OK" && status != "NO_MATCH" {
			status = "FAILED"
		}
		if m["dimension"] == "COVER" && integer(m["count"]) > 0 && m["checked"] != true {
			status = "UNVERIFIED"
		}
		return status
	case "dimension":
		items := list(m, "items")
		if m["dimension"] == "TEXT" && m["query"] != nil {
			items = rankedTextRows(obj(m, "query"), items, integer(m["limit"]))
		}
		if items == nil {
			items = []any{}
		}
		if m["dimension"] == "LYRICS" {
			score := func(v any) int {
				switch get(v, "format") {
				case "ttml", "yrc", "qrc":
					return 2
				case "lrc":
					return 1
				}
				return 0
			}
			slices.SortStableFunc(items, func(a, b any) int { return cmp.Compare(score(b), score(a)) })
		}
		failures := distinctRows(list(m, "failures"))
		sources := []any{}
		for _, f := range failures {
			sources = uniq(sources, get(f, "source"))
		}
		status := "NO_MATCH"
		switch {
		case len(items) > 0:
			status = "OK"
		case m["aborted"] == true:
			status = "ABORTED"
		case len(failures) > 0:
			status = "NETWORK"
		}
		return object{"status": status, "items": items, "failedSources": sources, "sourceFailures": failures}
	case "merge":
		result := obj(m, "result")
		for _, k := range []string{"text", "cover", "lyrics"} {
			row := obj(result, k)
			if m["aborted"] == true && row["status"] == "NO_MATCH" && len(list(row, "items")) == 0 {
				row["status"] = "ABORTED"
			}
			before := obj(m, "previous", k)
			if before == nil {
				continue
			}
			if len(list(before, "failedSources")) == 0 {
				result[k] = before
				continue
			}
			previous := list(before, "items")
			distinct := distinctRows
			if k == "lyrics" {
				distinct = distinctLyrics
			}
			items := distinct(append(previous, list(row, "items")...))
			row["items"] = items
			if len(items) > 0 {
				row["status"] = "OK"
			}
			if len(previous) > 0 {
				row["defaultIndex"] = before["defaultIndex"]
			}
		}
		return result
	case "review":
		network := false
		for _, key := range []string{"text", "cover", "lyrics"} {
			if len(list(m, "result", key, "items")) > 0 {
				return "ready"
			}
			if get(m, "result", key, "status") == "NETWORK" {
				network = true
			}
		}
		if network {
			return "network"
		}
		return "empty"
	}
	return nil
}
