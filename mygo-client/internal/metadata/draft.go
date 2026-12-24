package metadata

var dimensionsOrder = []string{"text", "cover", "lyrics"}

func draft(m object) any {
	if m["cmd"] == "save" || m["cmd"] == "read" {
		d := obj(m, "doc")
		if m["cmd"] == "save" {
			delete(m, "cmd")
			d = obj(draft(m))
		}
		if d == nil || d["baseline"] == nil || d["songId"] == nil || len(list(d, "inputSources")) < 2 {
			return nil
		}
		return object{"doc": d, "songId": d["songId"], "title": d["title"], "fileRevision": d["fileRevision"], "baseline": d["baseline"],
			"keyword": object{"title": val(at(d, 0, "input")), "artist": val(at(d, 1, "input")), "album": val(at(d, 2, "input"))},
			"sources": object{"metadata": at(d, 0, "inputSources"), "lyrics": at(d, 1, "inputSources")}}
	}
	d := obj(m, "doc")
	if d == nil {
		s := obj(m, "state")
		d = object{"version": 1, "songId": get(s, "song", "id"), "baseline": m["baseline"], "fileRevision": m["revision"], "fields": s["textFieldIndices"], "checked": s["checkedFields"]}
		for _, f := range fields {
			d[f] = s[editKey(f)]
		}
		for k, v := range map[string]any{"query": s["keyword"], "input": m["input"]} {
			d[k] = []any{get(v, "title"), get(v, "artist"), get(v, "album")}
		}
		for k, v := range map[string]any{"sources": s["sources"], "inputSources": m["sources"]} {
			d[k] = []any{get(v, "metadata"), get(v, "lyrics")}
		}
		for _, key := range dimensionsOrder {
			d[key] = get(s, key, "items")
			d[key+"Index"] = s["selected"+upper(key)+"Index"]
			for k, v := range map[string]string{"failures": "failedSources", "statuses": "status", "defaults": "defaultIndex", "failureDetails": "sourceFailures"} {
				d[k] = append(list(d, k), get(s, key, v))
			}
		}
		for _, v := range list(d, "cover") {
			obj(v)["url"] = get(v, "remoteUrl")
			delete(obj(v), "remoteUrl")
		}
		for _, v := range list(d, "lyrics") {
			obj(v)["translation"] = get(v, "translationText")
			delete(obj(v), "translationText")
		}
		return d
	}
	if d["songId"] != get(m, "song", "id") || d["version"] != nil && integer(d["version"]) != 1 {
		return nil
	}
	s := object{"song": m["song"], "nextSongId": m["next"], "restoredDraft": true, "textFieldIndices": d["fields"], "checkedFields": []any{}}
	same := d["baseline"] == m["baseline"] && d["fileRevision"] != nil && d["fileRevision"] == m["revision"]
	s["draftBaselineChanged"] = !same
	if same {
		s["checkedFields"] = d["checked"]
	}
	for _, f := range fields {
		s[editKey(f)] = d[f]
	}
	s["keyword"] = object{"title": val(at(d, 0, "query")), "artist": val(at(d, 1, "query")), "album": val(at(d, 2, "query"))}
	s["sources"] = object{"metadata": at(d, 0, "sources"), "lyrics": at(d, 1, "sources")}
	for _, n := range obj(d, "fields") {
		if at(d, integer(n), "text") == nil {
			return nil
		}
	}
	for i, key := range dimensionsOrder {
		idx := d[key+"Index"]
		if idx != nil && (key != "text" || len(list(d, key)) > 0) && at(d, integer(idx), key) == nil {
			return nil
		}
		s["selected"+upper(key)+"Index"] = idx
		failed := at(d, i, "failures")
		if failed == nil {
			failed = []any{}
		}
		s[key] = object{"items": d[key], "status": at(d, i, "statuses"), "defaultIndex": at(d, i, "defaults"), "failedSources": failed, "sourceFailures": at(d, i, "failureDetails")}
	}
	for _, v := range list(d, "cover") {
		if row := obj(v); row != nil {
			row["remoteUrl"] = row["url"]
		}
	}
	for _, v := range list(d, "lyrics") {
		if row := obj(v); row != nil {
			row["translationText"] = row["translation"]
		}
	}
	return s
}
