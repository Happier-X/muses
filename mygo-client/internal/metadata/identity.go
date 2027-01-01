package metadata

import (
	"golang.org/x/text/unicode/norm"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var artistSplit = regexp.MustCompile("(?i)[/、,&;|+]+|[[:space:]]+(?:feat[.]?|ft[.]?|featuring)[[:space:]]+")
var artistAlias = regexp.MustCompile("^([^()]+)[(]([^()]+)[)]$")

func SongIdentity(text string) string {
	return normalizedIdentity(norm.NFKC.String(text))
}

func normalizedIdentity(text string) string {
	return strings.Map(func(r rune) rune {
		if r <= 0xffff && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return unicode.ToLower(r)
		}
		return -1
	}, text)
}

type aliases [2]string

func artistLanguage(s string) int {
	lang := 0
	for _, r := range s {
		switch {
		case r >= '一' && r <= '鿿':
			lang |= 1
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			lang |= 2
		}
	}
	return lang
}

func artistsOf(text string) []aliases {
	text = norm.NFKC.String(text)
	parts := []string{text}
	if strings.ContainsAny(text, "/、,&;|+ \t\n\r\v\f") {
		parts = artistSplit.Split(text, -1)
	}
	var artists []aliases
	for _, raw := range parts {
		name := normalizedIdentity(raw)
		if name == "" {
			continue
		}
		pair := aliases{name, ""}
		if strings.Contains(raw, "(") {
			parts := artistAlias.FindStringSubmatch(strings.TrimSpace(raw))
			if parts != nil {
				a, b := artistLanguage(parts[1]), artistLanguage(parts[2])
				if a == 1 && b == 2 || a == 2 && b == 1 {
					pair = aliases{normalizedIdentity(parts[1]), normalizedIdentity(parts[2])}
					if pair[0] > pair[1] {
						pair[0], pair[1] = pair[1], pair[0]
					}
				}
			}
		}
		if !slices.Contains(artists, pair) {
			artists = append(artists, pair)
		}
	}
	return artists
}

// 每位歌手只能配对一次。双语别名有多个候选时，允许调整之前的配对。
func SameArtists(left, right string) bool {
	a := artistsOf(left)
	if left == right {
		return len(a) != 0
	}
	b := artistsOf(right)
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	if len(a) == 1 {
		return slices.Contains(b[0][:], a[0][0]) || a[0][1] != "" && slices.Contains(b[0][:], a[0][1])
	}
	owners := make([]int, len(b))
	var match func(int, []bool) bool
	match = func(i int, seen []bool) bool {
		for j, pair := range b {
			if seen[j] || !(slices.Contains(pair[:], a[i][0]) || a[i][1] != "" && slices.Contains(pair[:], a[i][1])) {
				continue
			}
			seen[j] = true
			if owners[j] == 0 || match(owners[j]-1, seen) {
				owners[j] = i + 1
				return true
			}
		}
		return false
	}
	seen := make([]bool, len(b))
	for i := range a {
		clear(seen)
		if !match(i, seen) {
			return false
		}
	}
	return true
}

func sameTrack(left, right any) bool {
	if get(left, "id") == get(right, "id") {
		return true
	}
	name := SongIdentity(val(left, "title"))
	return name != "" && name == SongIdentity(val(right, "title")) && SameArtists(val(left, "artist"), val(right, "artist"))
}
func duplicates(m object) any {
	ids := []int{}
	for i, row := range list(m, "items") {
		if sameTrack(m["song"], row) {
			ids = append(ids, i)
		}
	}
	return ids
}
