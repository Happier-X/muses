package metadata

// 显示协议只输出真实逐字时间。伴唱和注音递归使用同一套词时间。
func displayWords(out, src object, key string) {
	words := list(src, key)
	if len(words) == 0 {
		return
	}
	result := make([]object, 0, len(words))
	for _, w := range words {
		word := object{"text": get(w, "text"), "startTimeMs": get(w, "startTimeMs"), "endTimeMs": get(w, "endTimeMs")}
		displayWords(word, obj(w), "ruby")
		result = append(result, word)
	}
	out[key] = result
}
func displayLines(rows []any, voice bool) []object {
	result := make([]object, 0, len(rows))
	for _, v := range rows {
		l := obj(v)
		out := object{"timeMs": l["timeMs"], "text": l["text"], "translation": l["translation"], "romanization": l["romanization"]}
		if l["durationMs"] != nil {
			out["durationMs"] = l["durationMs"]
		}
		if agent := obj(l, "agent"); agent != nil {
			out["agentId"] = agent["id"]
			out["flipped"] = agent["alignment"] == "Flipped"
		}
		if l["timingKind"] == "Precise" {
			displayWords(out, l, "syllables")
		}
		if !voice {
			out["ms"] = l["timeMs"]
			displayWords(out, l, "romanizationSyllables")
			if voices := list(l, "accompaniment"); len(voices) > 0 {
				out["accompaniment"] = displayLines(voices, true)
			}
		}
		result = append(result, out)
	}
	return result
}
func lyricDisplay(m object) any {
	switch m["cmd"] {
	case "timed":
		return displayLines(list(m, "lines"), false)
	case "notification":
		rows := []object{}
		for _, l := range list(m, "lines") {
			rows = append(rows, object{"ms": get(l, "timeMs"), "text": get(l, "text")})
		}
		return object{"service": object{"lines": rows}}
	case "overlay":
		out := object{"songId": m["id"]}
		for _, key := range []string{"page", "service"} {
			s := obj(m, key)
			if s["songId"] != m["id"] {
				continue
			}
			row := object{"songId": s["songId"], "title": s["title"], "artist": s["artist"]}
			if s["raw"] != nil {
				row["raw"], row["format"] = s["raw"], s["format"]
			} else {
				row["lines"] = displayLines(list(s, "document", "lines"), false)
			}
			out[key] = row
		}
		return out
	}
	return nil
}
