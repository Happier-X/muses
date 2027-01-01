package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	metasearch "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/preferences"
	"slices"
	"strings"
)

var songIdentity = metasearch.SongIdentity
var sameArtists = metasearch.SameArtists

type favoriteIndex struct {
	ids     map[string]bool
	artists map[string][]string
}

func newFavoriteIndex() favoriteIndex {
	return favoriteIndex{ids: make(map[string]bool), artists: make(map[string][]string)}
}

func (index favoriteIndex) add(track song) {
	index.addTitle(track, songIdentity(track.Title))
}

func (index favoriteIndex) addTitle(track song, title string) {
	index.ids[track.ID] = true
	if title != "" {
		index.artists[title] = append(index.artists[title], track.Artist)
	}
}

func (index favoriteIndex) contains(track song) bool {
	return index.ids[track.ID] || index.hasArtist(songIdentity(track.Title), track.Artist)
}

func (index favoriteIndex) hasArtist(title, artist string) bool {
	return slices.ContainsFunc(index.artists[title], func(other string) bool { return sameArtists(artist, other) })
}

// 计数和实际下载共用判重路径，只有需要曲目时才收集结果。
func (index favoriteIndex) visitMissing(candidates []song, visit func(song)) int {
	count := 0
	for _, track := range candidates {
		if index.ids[track.ID] {
			continue
		}
		title := songIdentity(track.Title)
		if index.hasArtist(title, track.Artist) {
			continue
		}
		index.addTitle(track, title)
		count++
		if visit != nil {
			visit(track)
		}
	}
	return count
}

func combineFavorites(local, online []song) []song {
	if len(online) == 0 {
		return local
	}
	size := len(local) + len(online)
	index := favoriteIndex{ids: make(map[string]bool, size), artists: make(map[string][]string, size)}
	for _, track := range local {
		index.add(track)
	}
	result := local
	index.visitMissing(online, func(track song) {
		result = append(result, track)
	})
	return result
}

// 下载页只读取收藏的歌曲身份，复用曲库索引去除已入库和跨平台重复的版本。
// 启动下载时重新读收藏和曲库，沿用同一套去重规则。
func loadDownloadQueue(ctx context.Context) (downloadQueue, error) {
	response, err := downloadView(ctx)
	if err != nil {
		return downloadQueue{}, err
	}
	queue := response.downloadQueue
	if response.FavoriteCandidates == nil {
		if response.LegacyMissing != nil {
			queue.MissingFavorites = *response.LegacyMissing
			return queue, nil
		}
		candidates, err := onlineFavorites(ctx)
		if err != nil {
			queue.MissingFavorites = -1
			return queue, nil
		}
		response.FavoriteCandidates = candidates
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
	queue.MissingFavorites = index.visitMissing(response.FavoriteCandidates, nil)
	return queue, nil
}

func missingFavorites(index favoriteIndex, candidates []song) []song {
	var missing []song
	index.visitMissing(candidates, func(candidate song) { missing = append(missing, candidate) })
	return missing
}

type favoriteRecord struct {
	Liked bool
	Track struct {
		ID, SourceID, Reference, Title, Artist, Album, CoverURI string
		DurationMs                                              int64
	}
}

func readFavoriteRecords(ctx context.Context) ([]favoriteRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg, err := platformUpdateConfig(ctx)
	if err != nil {
		return nil, err
	}
	p, err := preferences.Load(cfg.LegacySettings, "favorite_songs_v1")
	if err != nil {
		return nil, err
	}
	raw := p.String("favorite_songs_v1")
	if raw == "" {
		return nil, nil
	}
	var selections []favoriteRecord
	if json.Unmarshal([]byte(raw), &selections) != nil {
		return nil, errors.New("收藏数据格式无效")
	}
	return selections, ctx.Err()
}

func onlineFavorites(ctx context.Context) ([]song, error) {
	selections, err := readFavoriteRecords(ctx)
	if err != nil {
		return nil, err
	}
	var result []song
	for _, item := range selections {
		v := item.Track
		if !item.Liked || v.ID == "" || !validTrackReference(v.Reference) {
			continue
		}
		result = append(result, song{ID: v.ID, Title: v.Title, Artist: v.Artist, Album: v.Album, DurationMs: v.DurationMs, HasCover: strings.TrimSpace(v.CoverURI) != ""})
	}
	return result, nil
}

func validTrackReference(uri string) bool {
	raw, ok := strings.CutPrefix(uri, "muslx://")
	if !ok {
		return false
	}
	platform, rest, ok := strings.Cut(raw, "/")
	if !ok || strings.TrimSpace(platform) == "" {
		return false
	}
	encoded, _, _ := strings.Cut(rest, "?")
	if encoded == "" {
		return false
	}
	// 这里只校验格式。常见的在线引用在栈上解码，长引用仍按实际长度分配。
	encoded = strings.TrimRight(encoded, "=")
	var scratch [1024]byte
	if base64.RawURLEncoding.DecodedLen(len(encoded)) > len(scratch) {
		_, err := base64.RawURLEncoding.DecodeString(encoded)
		return err == nil
	}
	_, err := base64.RawURLEncoding.Decode(scratch[:], []byte(encoded))
	return err == nil
}

func loadFavorites(ctx context.Context) (library, error) {
	online, err := onlineFavorites(ctx)
	if err != nil {
		return library{}, err
	}
	var list library
	if err := collectionSongs(ctx, "favorites", "", &list); err != nil {
		return library{}, err
	}
	list.Songs = combineFavorites(list.Songs, online)
	return list, nil
}
