package metadata

import (
	"slices"
	"strings"
)

var batchKeys = []string{"title", "artist", "album", "cover", "lyrics"}

func upper(k string) string { return strings.ToUpper(k[:1]) + k[1:] }
func batchValue(row object, k string) any {
	if k == "cover" {
		return row["coverUrl"]
	}
	if v := row["edit"+upper(k)]; v != nil {
		return v
	}
	return row["matched"+upper(k)]
}
func batchAvailable(row object) []any {
	out := []any{}
	for _, k := range batchKeys {
		cur := "current" + upper(k)
		if k == "cover" {
			cur = "currentCoverUri"
		}
		if v := batchValue(row, k); str(v) != "" && v != row[cur] {
			out = append(out, k)
		}
	}
	return out
}
func batchPatch(row object, fields []any) object {
	patch := object{}
	for _, raw := range fields {
		key := val(raw)
		name := key
		if name == "cover" {
			name = "coverRemoteUrl"
		}
		patch[name] = batchValue(row, key)
	}
	return patch
}

func batch(m object) any {
	cmd := str(m, "cmd")
	if cmd == "lyrics" {
		return batchValue(obj(m, "row"), "lyrics")
	}
	if cmd == "action" {
		body := obj(m, "body")
		action := val(body, "action")
		if verb := map[string]string{"toggleChecked": "toggle", "toggleField": "toggleField", "setAllChecked": "all", "setAllFields": "setField", "selectFields": "select", "edit": "edit", "byId": "byId", "focus": "focus"}[action]; verb != "" {
			cmd = verb
		} else {
			return nil
		}
		for _, k := range []string{"id", "field", "checked", "selection", "title", "artist", "album", "lyrics"} {
			m[k] = body[k]
		}
		m["fields"] = body["selected"]
	}
	if cmd == "fields" {
		return batchAvailable(obj(m, "row"))
	}
	rows := list(m, "items")
	out := []object{}
	changes := object{}
	for _, v := range rows {
		row := obj(v)
		id := val(row, "songId")
		chosen := list(row, "checkedFields")
		allowed := batchAvailable(row)
		if cmd == "summary" {
			out = append(out, object{"id": id, "title": row["songTitle"], "currentTitle": row["currentTitle"], "artist": row["currentArtist"], "album": row["currentAlbum"], "resolvedTitle": batchValue(row, "title"), "resolvedArtist": batchValue(row, "artist"), "resolvedAlbum": batchValue(row, "album"), "hasCurrentCover": str(row, "currentCoverUri") != "", "hasCurrentLyrics": str(row, "currentLyrics") != "", "coverUrl": row["coverUrl"], "confidence": row["confidence"], "checkedFields": chosen, "failedRequests": row["failedRequests"], "fields": allowed})
			continue
		}
		if cmd == "changes" {
			fields := slices.DeleteFunc(allowed, func(k any) bool { return !slices.Contains(chosen, k) })
			if len(fields) > 0 {
				changes[id] = batchPatch(row, fields)
			}
			continue
		}
		if cmd == "edit" || cmd == "toggle" || cmd == "toggleField" {
			if m["id"] != id {
				continue
			}
		}
		field := str(m, "field")
		switch cmd {
		case "focus":
			if m["id"] == id {
				continue
			}
			chosen = []any{}
		case "toggle", "all":
			on := cmd == "toggle" && len(chosen) == 0 || cmd == "all" && m["checked"] == true
			chosen = []any{}
			if on {
				chosen = allowed
			}
		case "toggleField", "setField":
			ok := slices.Contains(allowed, any(field))
			if cmd == "toggleField" && !ok {
				continue
			}
			chosen = include(chosen, field, ok && (cmd == "toggleField" && !slices.Contains(chosen, any(field)) || cmd == "setField" && m["checked"] == true))
		case "edit", "select", "byId":
			if cmd == "edit" {
				for _, k := range []string{"title", "artist", "album", "lyrics"} {
					row["edit"+upper(k)] = m[k]
				}
				allowed = batchAvailable(row)
			} else if cmd == "select" {
				chosen = list(m, "fields")
			} else {
				chosen = list(m, "selection", id)
			}
			chosen = slices.DeleteFunc(chosen, func(x any) bool { return !slices.Contains(allowed, x) })
		}
		if chosen == nil {
			chosen = []any{}
		}
		row["checkedFields"] = chosen
		row["checked"] = len(chosen) > 0
	}
	if cmd == "summary" {
		return out
	}
	if cmd == "changes" {
		return changes
	}
	return rows
}
