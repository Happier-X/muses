package metadata

import (
	"muses/mygo-client/internal/contract"
	"muses/mygo-client/internal/lyric"
	"strings"
)

func cloudKeys(lyrics bool) []string {
	var target any = contract.CloudPlatformId("")
	if lyrics {
		target = contract.CloudLyricsPlatformId("")
	}
	return contract.Wires(target)
}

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
		out[k+"Keys"] = cloudKeys(k == "lyrics")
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
		// 同一组候选后续只收摘要。可选性取决于原文，格式暂时无法预览时仍可选择。
		items := list(s, "lyrics", "items")
		lyrics := list(m, "previews")
		if lyrics == nil {
			lyrics = make([]any, 0, len(items))
			for _, item := range items {
				raw := val(item, "text")
				p := lyric.CandidatePreview(raw, val(item, "format"))
				lyrics = append(lyrics, object{"source": get(item, "source"), "kind": p["kind"], "snippet": p["snippet"], "usable": strings.TrimSpace(raw) != ""})
			}
		} else if len(items) > 0 {
			for i, v := range lyrics {
				if row := obj(v); i < len(items) && row != nil {
					row["source"] = get(items[i], "source")
				}
			}
		} else if idx := s["selectedLyricsIndex"]; idx != nil && get(at(lyrics, integer(idx)), "usable") == true {
			out["available"] = uniq(list(out, "available"), "lyrics")
		}
		out["lyrics"] = lyrics
	}
	return out
}
