package lyric

import (
	"regexp"
	"strings"
	"unicode/utf16"
)

var declaration = regexp.MustCompile("(?i)<!\\s*(?:DOCTYPE|ENTITY)\\b")
var metadata = regexp.MustCompile("(?i)^\\[(?:ar|ti|al|by|offset|re|ve):.*]$")

func preview(raw, format string) map[string]any {
	if len(raw) > 256*1024 {
		n := 0
		for _, r := range raw {
			n += utf16.RuneLen(r)
			if n > 256*1024 {
				return map[string]any{"kind": "歌词较长"}
			}
		}
	}
	invalid := map[string]any{"kind": "格式待核对"}
	if declaration.MatchString(raw) {
		return invalid
	}
	xml := strings.HasPrefix(strings.TrimSpace(raw), "<")
	var lines []Line
	switch {
	case xml && format == "qrc" && !qrcContent.MatchString(raw):
		return invalid
	case format == "ttml" || xml && format != "qrc":
		lines = parseStoredTTML(raw)
	default:
		lines = Parse(raw, format)
	}
	var text []string
	kind := "逐行歌词"
	for _, line := range lines {
		if strings.TrimSpace(line.Text) == "" {
			continue
		}
		text = append(text, line.Text)
		if len(line.Syllables) > 0 {
			kind = "逐字歌词"
		}
	}
	if len(text) == 0 {
		if xml || format == "ttml" || format == "qrc" || format == "krc" || format == "yrc" {
			return invalid
		}
		kind = "纯文本歌词"
		for _, line := range splitLyricLines(raw) {
			line = strings.TrimSpace(line)
			if line != "" && !metadata.MatchString(line) {
				text = append(text, line)
			}
		}
		if len(text) == 0 {
			return map[string]any{"kind": "暂无正文"}
		}
	}
	return map[string]any{"kind": kind, "text": strings.Join(text, "\n")}
}

// CandidatePreview 列表和详情使用同一套解析规则。摘要按 UTF-16 长度截取，避免切断代理对。
func CandidatePreview(raw, format string) map[string]any {
	out := preview(raw, strings.ToLower(format))
	text, _ := out["text"].(string)
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		n := 0
		for i, r := range line {
			n += utf16.RuneLen(r)
			if n > 100 {
				line = line[:i] + "…"
				break
			}
		}
		lines = append(lines, line)
		if len(lines) == 3 {
			break
		}
	}
	snippet := strings.Join(lines, "\n")
	if snippet == "" {
		snippet = "暂无法生成歌词预览"
	}
	out["snippet"] = snippet
	return out
}
