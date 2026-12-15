package main

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type lyricLine struct {
	MS   int64
	Text string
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
			lines = append(lines, lyricLine{number(m[1]), text})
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
			plain = append(plain, lyricLine{-1, row})
			continue
		}
		row = wordTag.ReplaceAllString(row, "")
		for _, ms := range times {
			lines = append(lines, lyricLine{ms, row})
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
			out[n-1].Text += "\n" + l.Text
		} else {
			out = append(out, l)
		}
	}
	return out
}

func activeLine(lines []lyricLine, ms int64) int {
	if len(lines) == 0 || lines[0].MS < 0 {
		return -1
	}
	return sort.Search(len(lines), func(i int) bool { return lines[i].MS > ms }) - 1
}

func loadLyrics(ctx context.Context, id string) ([]lyricLine, error) {
	var doc lyrics
	if err := media(ctx, "/lyrics", id, &doc); err != nil {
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
