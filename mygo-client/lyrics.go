package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type lyricLine struct {
	MS, DurationMS                  int64
	Text, Translation, Romanization string
	AgentID                         string
	Flipped                         bool
	Syllables                       []lyricWord
	RomanizationSyllables           []lyricWord
	Accompaniment                   []lyricLine
}

type lyricWord struct {
	Text                   string
	StartTimeMS, EndTimeMS int64
	Ruby                   []lyricWord
}

type lyricInterlude struct {
	startMS, countdownEndMS, nextMS int64
	nextLine                        int
}

func sourceLyricInterludes(lines []lyricLine) []lyricInterlude {
	var gaps []lyricInterlude
	var start int64
	for index, line := range lines {
		next := line.MS
		for _, voice := range line.Accompaniment {
			next = min(next, voice.MS)
		}
		end := next - 250
		if end-start >= 4000 {
			gaps = append(gaps, lyricInterlude{start, end, next, index})
		}
		start = max(start, lyricAuthoredEnd(line))
	}
	return gaps
}

func lyricAuthoredEnd(line lyricLine) int64 {
	end := line.MS + max(0, line.DurationMS)
	for _, word := range line.Syllables {
		end = max(end, word.EndTimeMS)
		for _, ruby := range word.Ruby {
			end = max(end, ruby.EndTimeMS)
		}
	}
	for _, word := range line.RomanizationSyllables {
		end = max(end, word.EndTimeMS)
	}
	for _, voice := range line.Accompaniment {
		end = max(end, lyricAuthoredEnd(voice))
	}
	return end
}

func lyricActivationMS(line lyricLine) int64 {
	if len(line.Syllables) == 0 {
		return line.MS
	}
	start := line.Syllables[0].StartTimeMS
	for _, word := range line.Syllables[1:] {
		start = min(start, word.StartTimeMS)
	}
	return start
}

func lyricLineEnds(lines []lyricLine) (ends, maxEnds []int64) {
	ends = make([]int64, len(lines))
	maxEnds = make([]int64, len(lines))
	for i, line := range lines {
		duration := line.DurationMS
		if duration <= 0 && i+1 < len(lines) {
			duration = lines[i+1].MS - line.MS
		}
		if duration <= 0 {
			duration = 3000
		}
		ends[i] = max(line.MS+duration, lyricAuthoredEnd(line))
		maxEnds[i] = ends[i]
		if i > 0 {
			maxEnds[i] = max(maxEnds[i], maxEnds[i-1])
		}
	}
	return ends, maxEnds
}

func firstActiveLyricLine(lines []lyricLine, maxEnds []int64, position int64) int {
	i := sort.Search(len(maxEnds), func(i int) bool { return maxEnds[i] > position })
	if i < len(lines) && lines[i].MS >= 0 && lines[i].MS <= position {
		return i
	}
	return -1
}

func activeLyricInterlude(gaps []lyricInterlude, position int64) int {
	index := sort.Search(len(gaps), func(i int) bool { return gaps[i].nextMS > position })
	if index < len(gaps) && position >= gaps[index].startMS {
		return index
	}
	return -1
}

func (l *lyricLine) UnmarshalJSON(data []byte) error {
	type lineFields lyricLine
	wire := struct {
		*lineFields
		TimeMS *int64
	}{lineFields: (*lineFields)(l)}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if wire.TimeMS != nil {
		l.MS = *wire.TimeMS
	}
	return nil
}

func (w lyricWord) progress(ms int64) float32 {
	if ms < w.StartTimeMS {
		return 0
	}
	if ms >= w.EndTimeMS {
		return 1
	}
	return float32(ms-w.StartTimeMS) / float32(w.EndTimeMS-w.StartTimeMS)
}

type lyrics struct {
	Text, Format string
	Lines        []lyricLine
}

var (
	stamp     = regexp.MustCompile(`^\[(\d{1,4}):([0-5]?\d)(?:[.:](\d{1,3}))?\]`)
	offsetTag = regexp.MustCompile(`(?i)^\[offset:\s*([+-]?\d{1,9})\]`)
	metadata  = regexp.MustCompile(`(?i)^\[(ar|ti|al|by|au|re|ve|length|language|id):.*\]$`)
	wordTag   = regexp.MustCompile(`<\d+:\d{2}(?:\.\d+)?>`)
	wordLine  = regexp.MustCompile(`^\[(\d{1,10}),\d+\]`)
	syllable  = regexp.MustCompile(`\(\d+,\d+(?:,\d+)?\)`)
)

func number(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }

func parseLyrics(raw string) []lyricLine {
	var plain, lines []lyricLine
	var offset int64
	for _, row := range strings.Split(strings.TrimPrefix(raw, "\uFEFF"), "\n") {
		row = strings.TrimSpace(row)
		if row == "" || metadata.MatchString(row) {
			continue
		}
		if m := offsetTag.FindStringSubmatch(row); m != nil {
			offset = number(m[1])
			continue
		}
		if m := wordLine.FindStringSubmatch(row); m != nil {
			text := syllable.ReplaceAllString(row[len(m[0]):], "")
			lines = append(lines, lyricLine{MS: number(m[1]), Text: text})
			continue
		}
		var times []int64
		for {
			m := stamp.FindStringSubmatch(row)
			if m == nil {
				break
			}
			times = append(times, number(m[1])*60000+number(m[2])*1000+number((m[3] + "000")[:3]))
			row = strings.TrimSpace(row[len(m[0]):])
		}
		if len(times) == 0 {
			plain = append(plain, lyricLine{MS: -1, Text: row})
			continue
		}
		row = wordTag.ReplaceAllString(row, "")
		for _, ms := range times {
			lines = append(lines, lyricLine{MS: ms, Text: row})
		}
	}
	if len(lines) == 0 {
		return plain
	}
	for i := range lines {
		lines[i].MS = max(0, lines[i].MS-offset)
	}
	return groupLines(lines)
}

// 同一时间的原文和译文一起高亮。
func groupLines(lines []lyricLine) []lyricLine {
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].MS < lines[j].MS })
	out := lines[:0]
	for _, l := range lines {
		if strings.TrimSpace(l.Text) == "" {
			continue
		}
		if n := len(out); n > 0 && out[n-1].MS == l.MS {
			previous := &out[n-1]
			differentAgents := previous.AgentID != "" && l.AgentID != "" && previous.AgentID != l.AgentID
			if differentAgents || len(previous.Accompaniment) > 0 || len(l.Accompaniment) > 0 ||
				len(previous.RomanizationSyllables) > 0 || len(l.RomanizationSyllables) > 0 {
				out = append(out, l)
				continue
			}
			if len(previous.Syllables) == 0 && len(l.Syllables) == 0 {
				previous.Text += "\n" + l.Text
				continue
			}
			if len(l.Syllables) == 0 {
				previous.Translation = joinLyricText(previous.Translation, l.Text)
				continue
			}
			if len(previous.Syllables) == 0 {
				l.Translation = joinLyricText(l.Translation, previous.Text)
				*previous = l
				continue
			}
		}
		out = append(out, l)
	}
	return out
}

func joinLyricText(first, second string) string {
	if first == "" {
		return second
	}
	return first + "\n" + second
}

func romanizedLine(line lyricLine) lyricLine {
	text := line.Romanization
	if strings.TrimSpace(text) == "" {
		var builder strings.Builder
		for _, word := range line.RomanizationSyllables {
			builder.WriteString(word.Text)
		}
		text = builder.String()
	}
	return lyricLine{Text: text, Syllables: line.RomanizationSyllables}
}

func lyricLineAtStart(lines []lyricLine, ms int64) int {
	if len(lines) == 0 || lines[0].MS < 0 {
		return -1
	}
	return sort.Search(len(lines), func(i int) bool { return lines[i].MS > ms }) - 1
}

func activeLine(lines []lyricLine, ms int64) int {
	i := lyricLineAtStart(lines, ms)
	if i <= 0 {
		return i
	}
	words := lines[i].Syllables
	if len(words) == 0 {
		words = lines[i].RomanizationSyllables
	}
	if len(words) > 0 && words[0].StartTimeMS >= 0 && ms < words[0].StartTimeMS {
		return i - 1
	}
	return i
}

func loadLyrics(ctx context.Context, id string) ([]lyricLine, error) {
	var doc lyrics
	if err := loadLyricDocument(ctx, id, &doc); err != nil {
		return nil, err
	}
	if len(doc.Lines) > 0 {
		return groupLines(doc.Lines), nil
	}
	if doc.Format == "ttml" && strings.HasPrefix(strings.TrimSpace(doc.Text), "<") {
		return nil, fmt.Errorf("暂不支持此 TTML 歌词")
	}
	return parseLyrics(doc.Text), nil
}
