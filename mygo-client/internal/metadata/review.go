package metadata

import (
	"slices"
	"strings"
)

var fields = []string{"title", "artist", "album"}
var fieldLabels = []string{"标题", "歌手", "专辑"}

func editKey(f string) string { return "edit" + strings.ToUpper(f[:1]) + f[1:] }
func duration(song object) float64 {
	if ms := num(str(song, "durationMs")); ms > 0 {
		return ms / 1000
	}
	return num(str(song, "durationSec"))
}
func reviewQuery(s object) textItem {
	q := as[textItem](s["keyword"])
	q.DurationSec = duration(obj(s, "song"))
	return q
}
func defaultFields(s, hit object) []any {
	out := []any{}
	if hit == nil || evaluate(reviewQuery(s), as[textItem](hit)).Review {
		return out
	}
	for _, f := range fields {
		if str(hit, f) != "" && hit[f] != get(s, "song", f) {
			out = append(out, f)
		}
	}
	return out
}
func selected(s object, dim string) object {
	key := "selected" + strings.ToUpper(dim[:1]) + dim[1:] + "Index"
	if s[key] == nil {
		return nil
	}
	return obj(at(s, integer(s[key]), dim, "items"))
}
func fieldIndex(s object, f string) int {
	if x := get(s, "textFieldIndices", strings.ToUpper(f)); x != nil {
		return integer(x)
	}
	return integer(s["selectedTextIndex"])
}
func resolved(s object, f string) any {
	if v := s[editKey(f)]; v != nil {
		return v
	}
	return get(at(s, fieldIndex(s, f), "text", "items"), f)
}
func available(s object) []any {
	a := []any{}
	for _, f := range fields {
		if str(resolved(s, f)) != "" {
			a = append(a, f)
		}
	}
	if str(selected(s, "cover"), "remoteUrl") != "" {
		a = append(a, "cover")
	}
	if str(selected(s, "lyrics"), "text") != "" {
		a = append(a, "lyrics")
	}
	return a
}
func reviewFlow(m object, stage string) any {
	s := obj(m, "state")
	song := obj(s, "song")
	checked := list(s, "checkedFields")
	if checked == nil {
		checked = []any{}
	}
	switch stage {
	case "default":
		return defaultFields(s, obj(m, "hit"))
	case "available":
		return available(s)
	case "changes":
		out := object{}
		for _, f := range fields {
			if v := resolved(s, f); slices.Contains(checked, any(f)) && str(v) != "" && v != song[f] {
				out[f] = v
			}
		}
		if slices.Contains(checked, any("cover")) {
			out["coverRemoteUrl"] = selected(s, "cover")["remoteUrl"]
		}
		l := selected(s, "lyrics")
		if slices.Contains(checked, any("lyrics")) && str(l, "text") != "" && l["text"] != song["lyrics"] {
			out["lyrics"] = l["text"]
			out["lyricsFormat"] = l["format"]
			enumWire(out, "lyricsFormat", false, "lrc", "ttml", "qrc", "yrc")
		}
		return out
	case "single":
		return singleSnapshot(s, m)
	case "aiInput":
		return aiInput(s)
	}
	field := str(m, "field")
	idx := integer(m["index"])
	cmd := str(m, "cmd")
	overrides := obj(s, "textFieldIndices")
	if overrides == nil {
		overrides = object{}
		s["textFieldIndices"] = overrides
	}
	switch cmd {
	case "init":
		for _, d := range []string{"cover", "lyrics"} {
			if len(list(s, d, "items")) > 0 {
				s["selected"+strings.ToUpper(d[:1])+d[1:]+"Index"] = 0
			}
		}
		n := integer(get(s, "text", "defaultIndex"))
		s["selectedTextIndex"] = max(0, min(n, len(list(s, "text", "items"))-1))
		checked = defaultFields(s, obj(at(s, n, "text", "items")))
		if selected(s, "cover") != nil {
			checked = append(checked, "cover")
		}
		l := obj(at(s, integer(get(s, "lyrics", "defaultIndex")), "lyrics", "items"))
		if str(l, "text") != "" && l["text"] != song["lyrics"] {
			checked = append(checked, "lyrics")
		}
	case "field":
		if !slices.Contains(fields, field) {
			return nil
		}
		hit := obj(at(s, idx, "text", "items"))
		if str(hit, field) == "" {
			return nil
		}
		overrides[strings.ToUpper(field)] = idx
		s[editKey(field)] = nil
		checked = include(checked, field, hit[field] != song[field])
	case "text", "ai":
		if cmd == "ai" {
			idx = -1
			if n := get(m, "decision", "text", "index"); n != nil {
				idx = integer(n)
			}
			if n := get(m, "decision", "lyrics", "index"); n != nil {
				if l := obj(at(s, integer(n), "lyrics", "items")); str(l, "text") != "" {
					s["selectedLyricsIndex"] = n
					checked = include(checked, "lyrics", l["text"] != song["lyrics"])
				}
			}
		}
		hit := obj(at(s, idx, "text", "items"))
		if cmd == "text" && hit == nil {
			return nil
		}
		if hit != nil && (cmd == "text" || joined(str(hit, "title"), str(hit, "artist"), str(hit, "album")) != "") {
			if cmd == "text" {
				s["textFieldIndices"] = object{}
			}
			s["selectedTextIndex"] = idx
			defaults := defaultFields(s, hit)
			for _, f := range fields {
				if cmd == "ai" && (overrides[strings.ToUpper(f)] != nil || s[editKey(f)] != nil) {
					continue
				}
				s[editKey(f)] = nil
				checked = include(checked, f, slices.Contains(defaults, any(f)))
			}
		}
	case "cover", "lyrics":
		if at(s, idx, cmd, "items") == nil {
			return nil
		}
		s["selected"+strings.ToUpper(cmd[:1])+cmd[1:]+"Index"] = idx
	case "toggle":
		has := slices.Contains(checked, any(field))
		if !has && !slices.Contains(available(s), any(field)) {
			return nil
		}
		checked = include(checked, field, !has)
	case "edit":
		if !slices.Contains(fields, field) {
			return nil
		}
		s[editKey(field)] = nil
		if v := str(m, "input"); v != "" {
			s[editKey(field)] = v
		}
		checked = include(checked, field, true)
	default:
		return nil
	}
	s["checkedFields"] = checked
	return s
}
