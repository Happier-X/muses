package metadata

import "strings"

func truncate(v any, n int) string { t := []rune(val(v)); return string(t[:min(n, len(t))]) }
func excerpt(v any) string {
	t := []rune(val(v))
	if len(t) <= 1400 {
		return string(t)
	}
	return string(t[:1000]) + "\n（中间内容已省略）\n" + string(t[len(t)-400:])
}
func brief(v any) object {
	out := object{}
	for _, f := range fields {
		out[f] = truncate(get(v, f), 200)
	}
	return out
}
func aiInput(s object) object {
	song := obj(s, "song")
	o := brief(song)
	o["durationSec"] = duration(song)
	o["lyricsExcerpt"] = excerpt(song["lyrics"])
	for _, f := range fields {
		o[f+"Source"] = first(wire(get(song, "metaSources", f)), "unknown")
	}
	texts, lyrics := []object{}, []object{}
	for _, v := range list(s, "text", "items") {
		h := brief(v)
		h["source"] = wire(get(v, "source"))
		if n := num(str(v, "durationSec")); n > 0 {
			h["durationSec"] = n
		}
		for _, k := range []string{"recordingId", "releaseId", "versionInfo"} {
			if x := get(v, k); x != nil {
				h[k] = truncate(x, 200)
			}
		}
		texts = append(texts, h)
		if len(texts) == 12 {
			break
		}
	}
	for _, v := range list(s, "lyrics", "items") {
		lyrics = append(lyrics, object{"source": truncate(get(v, "source"), 40), "format": truncate(get(v, "format"), 40), "excerpt": excerpt(get(v, "text"))})
		if len(lyrics) == 12 {
			break
		}
	}
	return object{"original": o, "search": brief(s["keyword"]), "textCandidates": texts, "lyricsCandidates": lyrics}
}
func failures(s, m, out object) {
	sources := []any{}
	rows := []object{}
	for _, d := range []string{"text", "cover", "lyrics"} {
		for _, v := range list(s, d, "failedSources") {
			sources = uniq(sources, v)
		}
		for _, v := range list(s, d, "sourceFailures") {
			r := object{"source": get(v, "source"), "reason": get(m, "messages", str(v, "kind")), "httpStatus": get(v, "httpStatus")}
			if !hasRow(rows, r) {
				rows = append(rows, r)
			}
		}
	}
	out["failedSources"] = sources
	out["failures"] = rows
}
func hasRow(rows []object, v object) bool {
	for _, r := range rows {
		if r["source"] == v["source"] && r["reason"] == v["reason"] && r["httpStatus"] == v["httpStatus"] {
			return true
		}
	}
	return false
}
func diagnostics(m object) object {
	d := obj(m, "diagnostics")
	out := object{"running": d["running"], "error": d["error"], "completed": len(list(d, "rows"))}
	if q := obj(d, "query"); q != nil {
		out["query"] = val(q, "title") + " · " + val(q, "artist") + " · " + val(q, "album")
	}
	rows := []object{}
	for _, x := range list(d, "targets") {
		row := obj(x)
		for _, r := range list(d, "rows") {
			if get(r, "target", "source") != row["source"] || get(r, "target", "dimension") != row["dimension"] {
				continue
			}
			for _, k := range []string{"status", "imageChecked", "candidateCount", "elapsedMs"} {
				row[k] = get(r, k)
			}
			row["failure"] = get(m, "messages", str(r, "failure", "kind"))
			row["httpStatus"] = get(r, "failure", "httpStatus")
		}
		rows = append(rows, row)
	}
	out["rows"] = rows
	return out
}
func singleSnapshot(s, m object) object {
	out := object{"diagnostics": diagnostics(m)}
	failures(s, m, out)
	if s["song"] == nil {
		return out
	}
	song := obj(s, "song")
	q := reviewQuery(s)
	for _, f := range fields {
		out[f] = song[f]
		out["resolved"+editKey(f)[4:]] = resolved(s, f)
	}
	out["hasCurrentCover"] = str(song, "coverUri") != ""
	for _, k := range []string{"restoredDraft", "draftBaselineChanged"} {
		out[k] = s[k]
	}
	out["sourcesChanged"] = !sameSources(obj(s, "sources"), obj(m, "sources"))
	out["candidateMetadata"] = wire(get(s, "sources", "metadata"))
	out["candidateLyrics"] = wire(get(s, "sources", "lyrics"))
	out["retryingSources"] = s["retryingFailures"]
	for _, d := range []string{"Text", "Cover", "Lyrics"} {
		v := s["selected"+d+"Index"]
		if v == nil {
			v = -1
		}
		out["selected"+d] = v
	}
	out["checked"] = s["checkedFields"]
	out["available"] = available(s)
	out["defaultText"] = get(s, "text", "defaultIndex")
	texts, covers := []object{}, []object{}
	for _, v := range list(s, "text", "items") {
		t := object{"source": wire(get(v, "source")), "warnings": evaluate(q, as[textItem](v)).Warnings}
		for _, k := range []string{"title", "artist", "album", "versionInfo", "durationSec", "recordingId", "releaseId"} {
			t[k] = get(v, k)
		}
		texts = append(texts, t)
	}
	for _, v := range list(s, "cover", "items") {
		covers = append(covers, object{"url": get(v, "remoteUrl"), "source": wire(get(v, "source"))})
	}
	out["text"] = texts
	out["covers"] = covers
	whole := len(obj(s, "textFieldIndices")) == 0
	from := []object{}
	more := []any{}
	for i, f := range fields {
		idx := fieldIndex(s, f)
		var source any
		if s[editKey(f)] != nil {
			idx = -1
			source = "手动编辑"
			whole = false
		} else if idx >= 0 && idx < len(texts) {
			if str(texts[idx], f) != "" {
				source = texts[idx]["source"]
			}
			for _, w := range texts[idx]["warnings"].([]string) {
				if strings.Contains(w, "版本") || get(s, "textFieldIndices", strings.ToUpper(f)) != nil {
					more = uniq(more, fieldLabels[i]+"来源："+w)
				}
			}
		}
		from = append(from, object{"index": idx, "source": source})
	}
	out["fieldSources"] = from
	out["wholeTextSelected"] = whole
	if h := selected(s, "text"); h != nil {
		for _, f := range fields {
			h[f] = resolved(s, f)
		}
		e := evaluate(q, as[textItem](h))
		warnings := []any{}
		for _, w := range e.Warnings {
			warnings = uniq(warnings, w)
		}
		for _, w := range more {
			warnings = uniq(warnings, w)
		}
		out["warnings"] = warnings
		out["reasons"] = e.Reasons
		out["requiresReview"] = e.Review
	}
	return out
}
func sameSources(a, b object) bool {
	return a["metadata"] == b["metadata"] && a["lyrics"] == b["lyrics"]
}
