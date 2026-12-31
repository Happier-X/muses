package lyric

import (
	"cmp"

	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

var storedStamp = regexp.MustCompile(`\[(\d+):(\d+(?:[.:]\d+)?)\]`)
var storedLatin = regexp.MustCompile(`[a-zA-Z]`)
var storedHan = regexp.MustCompile(`[㐀-鿿]`)
var storedWordTiming = regexp.MustCompile(`\[\d+,\d+\]|\(\d+,\d+,\d+\)|(?i:<tt\b|<lyrics?\b|<\?xml|LyricContent=)`)

// 与旧版已入库的普通 LRC 一致，保留同一行的多时间戳与独立译文开关。
func storedLRC(text string, merge bool) []Line {
	rows := splitLyricLines(text)
	var lines []Line
	for _, raw := range rows {
		matches := storedStamp.FindAllStringSubmatchIndex(raw, -1)
		if len(matches) == 0 {
			continue
		}
		body := strings.TrimSpace(raw[matches[len(matches)-1][1]:])
		if body == "" {
			continue
		}
		for _, m := range matches {
			minutes, err := strconv.ParseInt(raw[m[2]:m[3]], 10, 64)
			if err != nil {
				continue
			}
			seconds, err := strconv.ParseFloat(strings.Replace(raw[m[4]:m[5]], ":", ".", 1), 64)
			if err != nil {
				continue
			}
			if lines == nil {
				lines = make([]Line, 0, min(len(rows), 1024))
			}
			lines = append(lines, Line{MS: int64((float64(minutes)*60 + seconds) * 1000), Text: body})
		}
	}
	slices.SortStableFunc(lines, func(a, b Line) int { return cmp.Compare(a.MS, b.MS) })
	result := lines[:0]
	for i, line := range lines {
		if i+1 < len(lines) {
			line.DurationMS = max(100, lines[i+1].MS-line.MS)
		} else {
			line.DurationMS = min(8000, max(2000, int64(len(utf16.Encode([]rune(line.Text))))*320))
		}
		if merge && len(result) > 0 {
			prev := &result[len(result)-1]
			if prev.MS == line.MS && prev.Translation == "" && storedLatin.MatchString(prev.Text) && !storedHan.MatchString(prev.Text) && storedHan.MatchString(line.Text) && !strings.Contains(line.Text, "版权") && !strings.Contains(line.Text, "著作权") && !strings.Contains(line.Text, "翻译作品") {
				prev.Translation = line.Text
				prev.DurationMS = line.DurationMS
				continue
			}
		}
		result = append(result, line)
	}
	if len(result)*4 < cap(lines)*3 {
		return slices.Clone(result)
	}
	clear(lines[len(result):])
	return result
}

var storedHeader = regexp.MustCompile("(?i)^\\[(bg:)?([0-9]{1,13}),([0-9]{1,13})\\]")
var storedParen = regexp.MustCompile("\\(([0-9]{1,13}),([0-9]{1,13})(?:,[0-9]+)?\\)")
var storedAngle = regexp.MustCompile("<([0-9]{1,13}),([0-9]{1,13}),[0-9]+>")
var qrcContent = regexp.MustCompile("(?is)lyriccontent\\s*=\\s*\"([^\"]*)\"")

func Parse(raw, format string) []Line {
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	if raw == "" {
		return nil
	}
	if format == "ttml" || strings.Contains(raw, "http://www.w3.org/ns/ttml") {
		if lines := parseStoredTTML(raw); len(lines) > 0 {
			return lines
		}
	}
	if m := qrcContent.FindStringSubmatch(raw); m != nil {
		raw = m[1]
		format = "qrc"
	}
	if format == "qrc" {
		raw = strings.NewReplacer("\\n", "\n", "\\r", "\r").Replace(html.UnescapeString(strings.TrimRight(raw, "\x00")))
	}
	if format == "qrc" || format == "krc" || format == "yrc" || storedWordTiming.MatchString(raw) || storedParen.MatchString(raw) {
		if lines := storedWordLines(raw, format); len(lines) > 0 {
			return lines
		}
	}
	return storedLRC(raw, true)
}

func storedWordLines(raw, format string) []Line {
	rows := splitLyricLines(raw)
	var lines []Line
	flipped := false
	for _, row := range rows {
		text := strings.TrimSpace(row)
		header := storedHeader.FindStringSubmatch(text)
		var line Line
		bg := false
		if header != nil {
			bg = header[1] != ""
			line.MS = number(header[2])
			line.DurationMS = max(1, number(header[3]))
			text = text[len(header[0]):]
		} else if strings.HasPrefix(text, "[") {
			continue
		}
		relative := storedAngle.MatchString(text)
		timing := storedParen
		if relative {
			timing = storedAngle
		}
		matches := timing.FindAllStringSubmatchIndex(text, -1)
		if len(matches) != 0 {
			line.Syllables = make([]Word, 0, len(matches))
		}
		for i, m := range matches {
			end := len(text)
			if i+1 < len(matches) {
				end = matches[i+1][0]
			}
			word := text[m[1]:end]
			if word == "" {
				continue
			}
			at := number(text[m[2]:m[3]])
			if relative || format == "qrc" && at < line.MS {
				at += line.MS
			}
			duration := max(1, number(text[m[4]:m[5]]))
			line.Syllables = append(line.Syllables, Word{Text: word, StartTimeMS: at, EndTimeMS: at + duration})
		}
		if header == nil {
			if len(line.Syllables) == 0 {
				continue
			}
			line.MS = line.Syllables[0].StartTimeMS
			line.DurationMS = max(1, line.Syllables[len(line.Syllables)-1].EndTimeMS-line.MS)
		}
		line.Text = joinWords(line.Syllables)
		if len(matches) == 0 {
			line.Text = strings.TrimSpace(text)
		}
		if line.Text == "" {
			continue
		}
		if bg {
			if len(lines) > 0 {
				parent := &lines[len(lines)-1]
				line.AgentID, line.Flipped = parent.AgentID, parent.Flipped
				parent.Accompaniment = append(parent.Accompaniment, line)
			}
			continue
		}
		if format == "qrc" {
			if strings.HasPrefix(line.Text, ":") || strings.HasPrefix(line.Text, "：") || strings.HasSuffix(line.Text, ":") || strings.HasSuffix(line.Text, "：") {
				flipped = !flipped
			}
			line.AgentID = "qrc-Normal"
			if flipped {
				line.AgentID = "qrc-Flipped"
				line.Flipped = true
			}
		}
		if lines == nil {
			lines = make([]Line, 0, min(len(rows), 1024))
		}
		lines = append(lines, line)
	}
	slices.SortStableFunc(lines, func(a, b Line) int { return cmp.Compare(a.MS, b.MS) })
	return lines
}

func number(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }

// 逐字文本和整行共用一份正文，避免任意一个字长期引用包含全部时间标记的原文。
func joinWords(words []Word) string {
	size := 0
	for _, word := range words {
		size += len(word.Text)
	}
	var body strings.Builder
	body.Grow(size)
	for i := range words {
		start := body.Len()
		body.WriteString(words[i].Text)
		words[i].Text = body.String()[start:]
	}
	return strings.TrimSpace(body.String())
}

func splitLyricLines(s string) []string {
	if strings.ContainsRune(s, '\r') {
		s = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s)
	}
	return strings.Split(s, "\n")
}
