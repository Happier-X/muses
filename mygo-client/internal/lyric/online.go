package lyric

import (
	"regexp"
	"slices"
	"sort"
	"strings"
)

var lxTiming = regexp.MustCompile("<(-?[0-9]{1,13}),(-?[0-9]{1,13})(?:,-?[0-9]+)?>")

func lxLines(raw, words string, merge bool) []Line {
	if strings.TrimSpace(words) == "" {
		words = raw
	}
	if lxTiming.MatchString(words) {
		lines := storedLRC(words, false)
		precise := false
		for i := range lines {
			l := &lines[i]
			l.DurationMS = 0
			matches := lxTiming.FindAllStringSubmatchIndex(l.Text, -1)
			if len(matches) == 0 {
				continue
			}
			var b strings.Builder
			var offset, last int64
			for j, m := range matches {
				end := len(l.Text)
				if j+1 < len(matches) {
					end = matches[j+1][0]
				}
				text := l.Text[m[1]:end]
				at := number(l.Text[m[2]:m[3]])
				if j == 0 && at < l.MS-200 {
					offset = l.MS
				}
				if text == "" {
					continue
				}
				start := max(last, at+offset)
				last = start + max(1, number(l.Text[m[4]:m[5]]))
				l.Syllables = append(l.Syllables, Word{Text: text, StartTimeMS: start, EndTimeMS: last})
				b.WriteString(text)
			}
			l.Text = strings.TrimSpace(b.String())
			if len(l.Syllables) > 0 {
				precise = true
				l.DurationMS = max(1, last-l.MS)
			}
		}
		if precise {
			return slices.DeleteFunc(lines, func(l Line) bool { return l.Text == "" })
		}
	}
	for _, s := range []string{raw, words} {
		if lines := storedLRC(lxTiming.ReplaceAllString(s, ""), merge); len(lines) > 0 {
			return lines
		}
	}
	for _, s := range []string{words, raw} {
		if lines := Parse(s, ""); len(lines) > 0 {
			return lines
		}
	}
	return nil
}

func distance(ms int64) int64 { return max(ms, -ms) }

// 先用中位数修正两个音源的整体时差，随后按时间顺序一对一匹配。
func annotate(lines, notes []Line, roman bool) {
	if len(notes) == 0 || len(lines) == 0 {
		return
	}
	var offsets []int64
	for i, l := range lines {
		j := i
		if len(notes) != len(lines) {
			j = sort.Search(len(notes), func(k int) bool { return notes[k].MS >= l.MS })
			if j > 0 && (j == len(notes) || distance(notes[j-1].MS-l.MS) <= distance(notes[j].MS-l.MS)) {
				j--
			}
		}
		delta := notes[j].MS - l.MS
		if distance(delta) <= 5000 {
			offsets = append(offsets, delta)
		}
	}
	var shift int64
	if len(offsets) > 0 {
		slices.Sort(offsets)
		shift = offsets[len(offsets)/2]
	}
	cursor := 0
	for i := range lines {
		l := &lines[i]
		target := l.MS + shift
		for cursor < len(notes) && notes[cursor].MS < target-1500 {
			cursor++
		}
		if cursor == len(notes) {
			break
		}
		for cursor+1 < len(notes) && distance(notes[cursor+1].MS-target) < distance(notes[cursor].MS-target) {
			cursor++
		}
		n := notes[cursor]
		if distance(n.MS-target) > 1500 {
			continue
		}
		cursor++
		if n.Text == l.Text {
			continue
		}
		if roman {
			l.Romanization = n.Text
			l.RomanizationSyllables = n.Syllables
			for j := range n.Syllables {
				w := &n.Syllables[j]
				w.StartTimeMS = max(0, w.StartTimeMS-shift)
				w.EndTimeMS = max(w.StartTimeMS+1, w.EndTimeMS-shift)
			}
		} else {
			l.Translation = n.Text
		}
	}
}

// QRC 的独立译文有时整首偏移。开头最多六行时差一致时，先按偏移匹配。
func annotateQRC(lines, notes []Line) {
	count := min(6, len(lines), len(notes))
	if count == 0 {
		return
	}
	similar := distance(int64(len(lines)-len(notes))) <= 2
	offsets := make([]int64, count)
	for i := range offsets {
		offsets[i] = notes[i].MS - lines[i].MS
	}
	slices.Sort(offsets)
	shift := offsets[count/2]
	consistent := similar && shift-offsets[0] <= 1500 && offsets[count-1]-shift <= 1500
	nearest := func(ms int64) int {
		j := sort.Search(len(notes), func(k int) bool { return notes[k].MS >= ms })
		if j > 0 && (j == len(notes) || distance(notes[j-1].MS-ms) <= distance(notes[j].MS-ms)) {
			j--
		}
		if distance(notes[j].MS-ms) > 1500 {
			return -1
		}
		return j
	}
	for i, l := range lines {
		j := -1
		if consistent {
			j = nearest(l.MS + shift)
		}
		if j < 0 {
			j = nearest(l.MS)
		}
		if j < 0 && similar && i < len(notes) {
			j = i
		}
		if j >= 0 && notes[j].Text != l.Text {
			lines[i].Translation = notes[j].Text
		}
	}
}
