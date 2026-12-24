package lyric

import (
	"cmp"
	"encoding/xml"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
)

// 保留混合内容的顺序，例如两个逐字标签之间的空格。
type ttmlNode struct {
	tag, text string
	attrs     map[string]string
	children  []*ttmlNode
}

func (n *ttmlNode) attr(k string) string { return n.attrs[k] }
func (n *ttmlNode) role() string         { return n.attr("role") }
func (n *ttmlNode) chinese() bool {
	lang := strings.ToLower(strings.TrimSpace(n.attr("lang")))
	return lang == "zh" || lang == "cmn" || strings.HasPrefix(lang, "zh-") || lang == "cmn-hans" || lang == "cmn-hant"
}

func readTTML(raw string) *ttmlNode {
	dec := xml.NewDecoder(strings.NewReader(raw))
	root := &ttmlNode{}
	stack := []*ttmlNode{root}
	for count := 0; count < 500000; count++ {
		tok, err := dec.Token()
		if err == io.EOF && len(stack) == 1 && len(root.children) == 1 {
			return root.children[0]
		}
		if err != nil {
			return nil
		}
		current := stack[len(stack)-1]
		var node *ttmlNode
		switch t := tok.(type) {
		case xml.StartElement:
			if len(stack) > 64 || len(t.Attr) > 128 {
				return nil
			}
			node = &ttmlNode{tag: t.Name.Local, attrs: map[string]string{}}
			for _, a := range t.Attr {
				node.attrs[a.Name.Local] = a.Value
			}
			stack = append(stack, node)
		case xml.CharData:
			if len(stack) == 1 {
				continue
			}
			node = &ttmlNode{text: string(t)}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.Directive:
			return nil
		}
		if node != nil {
			current.children = append(current.children, node)
		}
	}
	return nil
}
func (n *ttmlNode) walk(visit func(*ttmlNode)) {
	visit(n)
	for _, c := range n.children {
		if c.tag != "" {
			c.walk(visit)
		}
	}
}
func (n *ttmlNode) content(primary bool) string {
	var b strings.Builder
	var collect func(*ttmlNode)
	collect = func(p *ttmlNode) {
		if primary && p != n {
			switch p.role() {
			case "x-translation", "x-roman", "x-bg":
				return
			}
			switch p.attr("ruby") {
			case "text", "textContainer", "delimiter":
				return
			}
		}
		if p.tag == "br" {
			b.WriteByte('\n')
		}
		b.WriteString(p.text)
		for _, c := range p.children {
			if primary && p.attr("ruby") == "container" && c.attr("ruby") != "base" {
				continue
			}
			collect(c)
		}
	}
	collect(n)
	return b.String()
}
func ttmlTime(s string) (int64, bool) {
	parts := strings.Split(strings.ReplaceAll(strings.TrimSpace(s), ",", "."), ":")
	if len(parts) > 3 {
		return 0, false
	}
	scale := 1000.0
	last := parts[len(parts)-1]
	if strings.HasSuffix(last, "ms") {
		scale = 1
		last = strings.TrimSuffix(last, "ms")
	} else {
		last = strings.TrimSuffix(last, "s")
	}
	v, err := strconv.ParseFloat(last, 64)
	if err != nil || math.IsNaN(v) || v < 0 {
		return 0, false
	}
	ms := v * scale
	factor := 60000.0
	for i := len(parts) - 2; i >= 0; i-- {
		value, e := strconv.ParseUint(parts[i], 10, 32)
		if e != nil {
			return 0, false
		}
		ms += float64(value) * factor
		factor *= 60
	}
	if ms > 1e13 {
		return 0, false
	}
	return int64(math.Round(ms)), true
}

func ttmlWords(n *ttmlNode) []Word {
	var words []Word
	for i, s := range n.children {
		if s.tag != "span" || s.role() == "x-translation" || s.role() == "x-roman" || s.role() == "x-bg" {
			continue
		}
		start, hasStart := ttmlTime(s.attr("begin"))
		end, hasEnd := ttmlTime(s.attr("end"))
		var ruby []Word
		if s.attr("ruby") == "container" {
			s.walk(func(c *ttmlNode) {
				if c.attr("ruby") != "text" {
					return
				}
				a, ok := ttmlTime(c.attr("begin"))
				if !ok {
					if !hasStart {
						return
					}
					a = start
				}
				b, ok := ttmlTime(c.attr("end"))
				if !ok {
					if !hasEnd {
						return
					}
					b = end
				}
				if text := strings.TrimSpace(c.content(false)); text != "" {
					ruby = append(ruby, Word{Text: text, StartTimeMS: a, EndTimeMS: max(a, b)})
				}
			})
			if len(ruby) > 0 {
				start, end = ruby[0].StartTimeMS, ruby[0].EndTimeMS
				for _, r := range ruby[1:] {
					start = min(start, r.StartTimeMS)
					end = max(end, r.EndTimeMS)
				}
				hasStart, hasEnd = true, true
			}
		}
		if !hasStart || !hasEnd {
			continue
		}
		text := s.content(true)
		if i+1 < len(n.children) {
			suffix := n.children[i+1].text
			if strings.TrimSpace(suffix) != "" || !strings.ContainsAny(suffix, "\r\n") {
				text += suffix
			}
		}
		if text != "" {
			words = append(words, Word{Text: text, StartTimeMS: start, EndTimeMS: max(start+1, end), Ruby: ruby})
		}
	}
	if len(words) > 0 {
		tail := &words[len(words)-1]
		tail.Text = strings.TrimRight(tail.Text, " \r\n\t")
	}
	return words
}

type ttmlMeta struct {
	agents      map[string]bool
	translation map[string]string
	roman       map[string][]string
}

func parseStoredTTML(raw string) []Line {
	root := readTTML(raw)
	if root == nil || root.tag != "tt" {
		return nil
	}
	meta := ttmlMeta{map[string]bool{}, map[string]string{}, map[string][]string{}}
	var paragraphs []*ttmlNode
	root.walk(func(n *ttmlNode) {
		switch n.tag {
		case "p":
			paragraphs = append(paragraphs, n)
		case "agent":
			if id := n.attr("id"); id != "" {
				meta.agents[id] = len(meta.agents) > 0
			}
		case "translation", "transliteration":
			n.walk(func(t *ttmlNode) {
				key := t.attr("for")
				if t.tag != "text" || key == "" {
					return
				}
				text := strings.TrimSpace(t.content(false))
				if text == "" {
					return
				}
				if n.tag == "translation" {
					if n.chinese() || t.chinese() {
						meta.translation[key] = text
					}
					return
				}
				var parts []string
				t.walk(func(s *ttmlNode) {
					if s.tag == "span" {
						if v := strings.TrimSpace(s.content(false)); v != "" {
							parts = append(parts, v)
						}
					}
				})
				if len(parts) == 0 {
					parts = []string{text}
				}
				meta.roman[key] = parts
			})
		}
	})
	var lines []Line
	for _, p := range paragraphs {
		line, ok := meta.line(p, "", false)
		if ok {
			lines = append(lines, line)
		}
	}
	slices.SortStableFunc(lines, func(a, b Line) int { return cmp.Compare(a.MS, b.MS) })
	return lines
}

func (m ttmlMeta) line(n *ttmlNode, key string, bg bool) (Line, bool) {
	var l Line
	start, hasStart := ttmlTime(n.attr("begin"))
	end, hasEnd := ttmlTime(n.attr("end"))
	if !bg && !hasStart {
		return l, false
	}
	if id := n.attr("key"); id != "" {
		key = id
	}
	if id := n.attr("agent"); id != "" {
		l.AgentID = id
		l.Flipped = m.agents[id]
	}
	l.Syllables = ttmlWords(n)
	if len(l.Syllables) > 0 {
		if !hasStart {
			start = l.Syllables[0].StartTimeMS
		}
		if bg && !hasEnd {
			end = l.Syllables[len(l.Syllables)-1].EndTimeMS
			hasEnd = true
		}
		var text strings.Builder
		for _, w := range l.Syllables {
			text.WriteString(w.Text)
		}
		l.Text = strings.TrimSpace(text.String())
	} else {
		l.Text = strings.TrimSpace(n.content(true))
	}
	l.MS = start
	if hasEnd {
		l.DurationMS = max(1, end-start)
	}
	l.Translation = m.translation[key]
	if i := strings.LastIndex(l.Translation, "（"); i >= 0 && strings.HasSuffix(l.Translation, "）") {
		if bg {
			l.Translation = strings.TrimSuffix(l.Translation[i+len("（"):], "）")
		} else {
			l.Translation = strings.TrimSpace(l.Translation[:i])
		}
	}
	var roman []string
	for _, s := range n.children {
		if s.tag != "span" {
			continue
		}
		switch s.role() {
		case "x-bg":
			if !bg {
				if voice, ok := m.line(s, key, true); ok {
					voice.AgentID, voice.Flipped = l.AgentID, l.Flipped
					l.Accompaniment = append(l.Accompaniment, voice)
				}
			}
		case "x-translation":
			if s.attr("lang") == "" || s.chinese() {
				l.Translation = strings.TrimSpace(s.content(false))
			}
		case "x-roman":
			l.Romanization = strings.TrimSpace(s.content(false))
		default:
			for _, r := range s.children {
				if r.role() == "x-roman" {
					roman = append(roman, strings.TrimSpace(r.content(false)))
					break
				}
			}
		}
	}
	parts := m.roman[key]
	if l.Romanization == "" {
		l.Romanization = strings.Join(roman, " ")
	}
	if l.Romanization == "" && !bg {
		l.Romanization = strings.Join(parts, " ")
	}
	if !bg && len(parts) == len(l.Syllables) {
		for i, text := range parts {
			w := l.Syllables[i]
			w.Text = text
			w.Ruby = nil
			l.RomanizationSyllables = append(l.RomanizationSyllables, w)
		}
	}
	return l, l.Text != "" || len(l.Accompaniment) > 0
}
