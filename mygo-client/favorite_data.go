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

type favoriteIndex struct {
	ids     map[string]bool
	artists map[string][]string
}

func newFavoriteIndex() favoriteIndex {
	return favoriteIndex{ids: make(map[string]bool), artists: make(map[string][]string)}
}

func (index favoriteIndex) add(track song) {
	index.ids[track.ID] = true
	if title := songIdentity(track.Title); title != "" {
		index.artists[title] = append(index.artists[title], track.Artist)
	}
}

func (index favoriteIndex) contains(track song) bool {
	return index.ids[track.ID] || slices.ContainsFunc(index.artists[songIdentity(track.Title)], func(artist string) bool { return sameArtists(track.Artist, artist) })
}

func combineFavorites(local, online []song) []song {
	if len(online) == 0 {
		return local
	}
	index := newFavoriteIndex()
	for _, track := range local {
		index.add(track)
	}
	result := local
	for _, track := range online {
		if index.contains(track) {
			continue
		}
		result = append(result, track)
		index.add(track)
	}
	return result
}

// 下载页只读取收藏的歌曲身份，复用曲库索引去除已入库和跨平台重复的版本。
// 启动下载时，宿主会按最新的收藏和曲库再次核对。
func loadDownloadQueue(ctx context.Context) (downloadQueue, error) {
	var response struct {
		downloadQueue
		FavoriteCandidates []song
	}
	if err := call(ctx, downloadsPath, nil, &response); err != nil {
		return downloadQueue{}, err
	}
	queue := response.downloadQueue
	if response.FavoriteCandidates == nil {
		// 旧宿主直接返回未入库数量。
		return queue, nil
	}
	queue.MissingFavorites = 0
	if len(response.FavoriteCandidates) == 0 {
		return queue, nil
	}
	index, err := fixedFavorites(ctx)
	if err != nil {
		// 曲库暂时不可读时，保留下载和补传任务的操作。
		queue.MissingFavorites = -1
		return queue, nil
	}
	for _, candidate := range response.FavoriteCandidates {
		if !index.contains(candidate) {
			index.add(candidate)
			queue.MissingFavorites++
		}
	}
	return queue, nil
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
