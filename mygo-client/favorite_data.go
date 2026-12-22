package main

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var artistSplit = regexp.MustCompile("(?i)[/、,&;|+]+|[[:space:]]+(?:feat[.]?|ft[.]?|featuring)[[:space:]]+")
var artistAlias = regexp.MustCompile("^([^()]+)[(]([^()]+)[)]$")

func songIdentity(text string) string {
	return strings.Map(func(r rune) rune {
		if r <= 0xffff && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return unicode.ToLower(r)
		}
		return -1
	}, norm.NFKC.String(text))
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
	var artists []aliases
	for _, raw := range artistSplit.Split(norm.NFKC.String(text), -1) {
		name := songIdentity(raw)
		if name == "" {
			continue
		}
		pair := aliases{name, ""}
		if parts := artistAlias.FindStringSubmatch(strings.TrimSpace(raw)); parts != nil {
			a, b := artistLanguage(parts[1]), artistLanguage(parts[2])
			if a == 1 && b == 2 || a == 2 && b == 1 {
				pair = aliases{songIdentity(parts[1]), songIdentity(parts[2])}
				if pair[0] > pair[1] {
					pair[0], pair[1] = pair[1], pair[0]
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
func sameArtists(left, right string) bool {
	a, b := artistsOf(left), artistsOf(right)
	if len(a) == 0 || len(a) != len(b) {
		return false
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
	for i := range a {
		if !match(i, make([]bool, len(b))) {
			return false
		}
	}
	return true
}

func combineFavorites(local, online []song) []song {
	if len(online) == 0 {
		return local
	}
	ids := make(map[string]bool, len(local))
	byTitle := map[string][]string{}
	add := func(track song, title string) {
		ids[track.ID] = true
		if title != "" {
			byTitle[title] = append(byTitle[title], track.Artist)
		}
	}
	for _, track := range local {
		add(track, songIdentity(track.Title))
	}
	result := local
	for _, track := range online {
		title := songIdentity(track.Title)
		if ids[track.ID] || slices.ContainsFunc(byTitle[title], func(artist string) bool { return sameArtists(track.Artist, artist) }) {
			continue
		}
		result = append(result, track)
		add(track, title)
	}
	return result
}

func loadFavorites(ctx context.Context, _ string) (library, error) {
	var data struct{ Selections []song }
	if err := call(ctx, "/library/favorite-data", nil, &data); err != nil {
		return library{}, err
	}
	if data.Selections == nil {
		return library{}, errors.New("收藏快照不完整")
	}
	var list library
	if err := collectionSongs(ctx, "favorites", "", &list); err != nil {
		return library{}, err
	}
	list.Songs = combineFavorites(list.Songs, data.Selections)
	return list, nil
}
