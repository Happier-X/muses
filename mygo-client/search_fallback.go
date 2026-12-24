package main

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

func fallbackKey(v string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, v)
}

func fallbackArtists(v string) map[string]bool {
	set := map[string]bool{}
	for _, a := range strings.FieldsFunc(v, func(r rune) bool { return strings.ContainsRune("/、,，&;；", r) }) {
		if k := fallbackKey(a); k != "" {
			set[k] = true
		}
	}
	return set
}

func catalogCandidates(ctx context.Context, data []byte, lookup providerLookup) []byte {
	var request struct {
		Platform, MusicInfoJSON string
		Platforms               []string
	}
	empty := []byte("[]")
	if json.Unmarshal(data, &request) != nil {
		return empty
	}
	var info catalogObject
	dec := json.NewDecoder(strings.NewReader(request.MusicInfoJSON))
	dec.UseNumber()
	if dec.Decode(&info) != nil {
		return empty
	}
	name, artist, album := info.first("name", "songName", "title"), info.first("singer", "artist"), fallbackKey(info.str("album"))
	artists, duration := fallbackArtists(artist), info.num("interval", "duration")
	key := fallbackKey(name)
	if key == "" || len(artists) == 0 {
		return empty
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	var targets []string
	for _, id := range request.Platforms {
		if id != request.Platform && !slices.Contains(targets, id) && slices.ContainsFunc(catalogPlatforms(), func(p searchPlatform) bool { return p.ID == id }) {
			targets = append(targets, id)
		}
	}
	results := make([][]catalogSong, len(targets))
	var wg sync.WaitGroup
	for i, id := range targets {
		wg.Go(func() {
			page, err := lookup(ctx, providerRequest{Platform: id, Keyword: name + " " + artist, Page: 1, PageSize: 20})
			if err != nil {
				return
			}
			for _, song := range page.Songs {
				if song.Platform != id || fallbackKey(song.Name) != key || !maps.Equal(fallbackArtists(song.Artist), artists) {
					continue
				}
				if duration != nil && song.DurationMS != nil {
					if diff := *song.DurationMS/1000 - *duration; diff < -10 || diff > 10 {
						continue
					}
				}
				results[i] = append(results[i], song)
			}
		})
	}
	wg.Wait()
	// 同专辑优先，平台内保留原顺序，每个平台最多取两首。
	ordered := [][]catalogSong{{}, {}}
	for _, rows := range results {
		same, other := []catalogSong{}, []catalogSong{}
		for _, song := range rows {
			if album != "" && fallbackKey(song.Album) == album {
				same = append(same, song)
			} else {
				other = append(other, song)
			}
		}
		index := 1
		if len(same) > 0 {
			index = 0
		}
		ordered[index] = append(ordered[index], append(same, other...)[:min(2, len(rows))]...)
	}
	out, err := json.Marshal(append(ordered[0], ordered[1]...))
	if err != nil {
		return empty
	}
	return out
}
