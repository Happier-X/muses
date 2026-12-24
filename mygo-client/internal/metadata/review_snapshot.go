package metadata

// 审核界面与候选详情使用同一份来源和诊断快照。
func reviewSnapshot(m object) any {
	s := obj(m, "state")
	m["messages"] = providerMessages
	out := singleSnapshot(s, m)
	for _, k := range []string{"revision", "songTitle", "error", "draftWriteFailed", "lrcApi"} {
		out[k] = m[k]
	}
	for _, k := range []string{"title", "artist", "album"} {
		out[k+"Query"] = get(m, "keyword", k)
	}
	out["stage"] = m["page"]
	for _, k := range []string{"metadata", "lyrics"} {
		out[k+"Source"] = wire(get(m, "sources", k))
		keys := []string{}
		for _, v := range list(m, k+"Platforms") {
			keys = append(keys, wire(v))
		}
		out[k+"Keys"] = keys
	}
	if get(m, "diagnostics", "query") != nil {
		out["diagnosticMetadata"] = wire(get(m, "diagnostics", "sources", "metadata"))
		out["diagnosticLyrics"] = wire(get(m, "diagnostics", "sources", "lyrics"))
	}
	ai := object{}
	if d := obj(m, "decision"); d != nil {
		ai["ready"] = true
		for _, k := range []string{"text", "lyrics"} {
			ai[k+"Index"] = get(d, k, "index")
			ai[k+"Reason"] = get(d, k, "reason")
		}
	} else if m["matching"] == true {
		ai["running"] = true
	} else if m["aiError"] != nil {
		ai["error"] = m["aiError"]
	}
	out["ai"] = ai
	switch m["page"] {
	case "empty":
		if m["reason"] == "暂无匹配" {
			out["emptyReason"] = "未找到候选"
		} else {
			out["error"] = m["reason"]
		}
	case "success":
		for _, k := range []string{"writtenId", "nextId", "coverSkipped"} {
			out[k] = m[k]
		}
	case "review":
		lyrics := []object{}
		for i, v := range list(m, "previews") {
			row := obj(v)
			row["source"] = nil
			if items := list(s, "lyrics", "items"); i < len(items) {
				row["source"] = get(items[i], "source")
			}
			lyrics = append(lyrics, row)
		}
		out["lyrics"] = lyrics
	}
	return out
}
