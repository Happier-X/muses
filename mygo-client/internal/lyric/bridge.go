package lyric

import (
	"encoding/json"
	"strings"
)

type request struct {
	Preview, Snippet                              bool
	Format, Raw, Translation, Romanization, Words string
}

func (r request) parse() []Line {
	merge := strings.TrimSpace(r.Translation) == ""
	var lines []Line
	switch r.Format {
	case "lx":
		lines = lxLines(r.Raw, r.Words, merge)
	case "lrc":
		lines = storedLRC(r.Raw, merge)
		if len(lines) == 0 {
			lines = Parse(r.Raw, "")
		}
	default:
		lines = Parse(r.Raw, r.Format)
	}
	secondary := func(s string) []Line {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		if r.Format == "lx" {
			s = lxTiming.ReplaceAllString(s, "")
		}
		if r.Format == "qrc" || storedWordTiming.MatchString(s) {
			return Parse(s, r.Format)
		}
		return storedLRC(s, false)
	}
	if r.Format == "qrc" {
		annotateQRC(lines, secondary(r.Translation))
	} else {
		annotate(lines, secondary(r.Translation), false)
	}
	annotate(lines, secondary(r.Romanization), true)
	return lines
}

// ParseLX 供下载写标签直接使用，逐字时间和译文沿用播放页的解析与对齐规则。
func ParseLX(raw, translation, romanization, words string) []Line {
	if strings.TrimSpace(raw) == "" && strings.TrimSpace(words) == "" {
		return nil
	}
	return (request{Format: "lx", Raw: raw, Translation: translation, Romanization: romanization, Words: words}).parse()
}

// 平台标签写入与在线音源使用同一份文档，省略缺失的可选字段。
func platformLines(lines []Line) []map[string]any {
	out := make([]map[string]any, 0, len(lines))
	for _, l := range lines {
		row := map[string]any{"timeMs": l.MS, "text": l.Text}
		if l.DurationMS > 0 {
			row["durationMs"] = l.DurationMS
		}
		if len(l.Syllables) > 0 {
			row["syllables"] = l.Syllables
		} else {
			row["timingKind"] = "LineSynchronized"
		}
		if l.Translation != "" {
			row["translation"] = l.Translation
		}
		if l.Romanization != "" {
			row["romanization"] = l.Romanization
		}
		if len(l.RomanizationSyllables) > 0 {
			row["romanizationSyllables"] = l.RomanizationSyllables
		}
		if len(l.Accompaniment) > 0 {
			row["accompaniment"] = platformLines(l.Accompaniment)
		}
		if l.AgentID != "" {
			alignment := "Normal"
			if l.Flipped {
				alignment = "Flipped"
			}
			row["agent"] = map[string]string{"id": l.AgentID, "name": strings.TrimPrefix(l.AgentID, "qrc-"), "alignment": alignment}
		}
		out = append(out, row)
	}
	return out
}

func Dispatch(data []byte) []byte {
	var r request
	if json.Unmarshal(data, &r) != nil {
		return []byte("{\"lines\":[]}")
	}
	if r.Snippet {
		b, _ := json.Marshal(CandidatePreview(r.Raw, r.Format))
		return b
	}
	if r.Preview {
		b, _ := json.Marshal(preview(r.Raw, r.Format))
		return b
	}
	lines := r.parse()
	source, quality := "Local", "LineSynchronized"
	if len(lines) == 0 {
		quality = "Fallback"
	}
	for _, l := range lines {
		if len(l.Syllables) > 0 {
			quality = "WordSynchronized"
			break
		}
	}
	ttml := r.Format == "ttml" || strings.Contains(r.Raw, "http://www.w3.org/ns/ttml")
	if ttml && quality == "WordSynchronized" {
		quality = "Authored"
	}
	switch {
	case r.Format == "lx":
		source = "LxMusic"
	case ttml:
		source = "AmlL"
	case r.Format == "qrc" && quality == "WordSynchronized":
		source = "QQMusic"
	}
	pseudo := quality == "WordSynchronized" || ttml && quality == "LineSynchronized"
	b, _ := json.Marshal(map[string]any{"lines": platformLines(lines), "quality": quality, "source": source, "pseudoTimingAllowed": pseudo})
	return b
}
