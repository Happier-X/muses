package main

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
)

var librarySearchPages = struct {
	sync.Mutex
	next  int64
	order []string
	items map[string][]string
}{items: map[string][]string{}}

const maxLibrarySearchPages = 12

// 登记后页面独占这份列表。查询只读，页面淘汰也不会修改底层数组。
func registerLibrarySearchPage(ids []string) string {
	librarySearchPages.Lock()
	defer librarySearchPages.Unlock()
	librarySearchPages.next++
	id := "library:" + strconv.FormatInt(librarySearchPages.next, 10)
	librarySearchPages.items[id] = ids
	librarySearchPages.order = append(librarySearchPages.order, id)
	for len(librarySearchPages.order) > maxLibrarySearchPages {
		oldest := librarySearchPages.order[0]
		librarySearchPages.order = librarySearchPages.order[1:]
		delete(librarySearchPages.items, oldest)
	}
	return id
}

// searchLibrary 直接查询 Room 曲库，返回歌曲、专辑、艺术家分组并为播放队列登记页面。
func searchLibrary(ctx context.Context, keyword string) (searchPage, []collection, []collection, error) {
	term := strings.TrimSpace(keyword)
	if term == "" {
		return searchPage{}, nil, nil, errors.New("请输入曲库搜索关键词")
	}
	lowerTerm := strings.ToLower(term)
	page := searchPage{}
	var albums, artists []collection
	err := withIndexedLibrary(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id,title,coalesce(artist,''),coalesce(albumTitle,''),durationMs,coverUri,audioQuality,path
 FROM songs WHERE missing=0 AND (title LIKE '%'||?||'%' COLLATE NOCASE OR artist LIKE '%'||?||'%' COLLATE NOCASE OR albumTitle LIKE '%'||?||'%' COLLATE NOCASE)
 ORDER BY title COLLATE NOCASE ASC`, term, term, term)
		if err != nil {
			return err
		}
		for rows.Next() {
			var track song
			var cover, quality sql.NullString
			var path string
			if err := rows.Scan(&track.ID, &track.Title, &track.Artist, &track.Album, &track.DurationMs, &cover, &quality, &path); err != nil {
				rows.Close()
				return err
			}
			track.HasCover = cover.Valid && strings.TrimSpace(cover.String) != ""
			if quality.Valid {
				track.QualityLabel = quality.String
			} else {
				track.QualityLabel = audioFormat(path)
			}
			page.Songs = append(page.Songs, track)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		albumRows, err := tx.QueryContext(ctx, "SELECT id,title,coalesce(artist,''),songCount FROM albums ORDER BY title COLLATE NOCASE ASC")
		if err != nil {
			return err
		}
		for albumRows.Next() {
			var item collection
			if err := albumRows.Scan(&item.ID, &item.Title, &item.Artist, &item.SongCount); err != nil {
				albumRows.Close()
				return err
			}
			if strings.Contains(strings.ToLower(item.Title), lowerTerm) || strings.Contains(strings.ToLower(item.Artist), lowerTerm) {
				albums = append(albums, item)
			}
		}
		if err := albumRows.Err(); err != nil {
			albumRows.Close()
			return err
		}
		albumRows.Close()

		artistRows, err := tx.QueryContext(ctx, "SELECT id,name,songCount FROM artists ORDER BY name COLLATE NOCASE ASC")
		if err != nil {
			return err
		}
		for artistRows.Next() {
			var item collection
			if err := artistRows.Scan(&item.ID, &item.Name, &item.SongCount); err != nil {
				artistRows.Close()
				return err
			}
			if strings.Contains(strings.ToLower(item.Name), lowerTerm) {
				artists = append(artists, item)
			}
		}
		if err := artistRows.Err(); err != nil {
			artistRows.Close()
			return err
		}
		artistRows.Close()
		return nil
	})
	if err != nil {
		return searchPage{}, nil, nil, err
	}
	ids := make([]string, len(page.Songs))
	for i, track := range page.Songs {
		ids[i] = track.ID
	}
	page.PageID = registerLibrarySearchPage(ids)
	return page, albums, artists, nil
}

func librarySearchQueue(ctx context.Context, pageID, songID string) (string, []string, error) {
	librarySearchPages.Lock()
	ids, ok := librarySearchPages.items[pageID]
	librarySearchPages.Unlock()
	if !ok {
		return "", nil, errors.New("曲目列表已失效，请刷新页面")
	}
	if !slices.Contains(ids, songID) {
		return "", nil, errors.New("曲目已不在当前列表中")
	}
	playable := make(map[string]bool, len(ids))
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		const chunk = 900
		for start := 0; start < len(ids); start += chunk {
			end := min(start+chunk, len(ids))
			part := ids[start:end]
			placeholders := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
			args := make([]any, len(part))
			for i, id := range part {
				args[i] = id
			}
			rows, err := tx.QueryContext(ctx, "SELECT id FROM songs WHERE missing=0 AND id IN ("+placeholders+")", args...)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return err
				}
				playable[id] = true
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return err
			}
			rows.Close()
		}
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	if !playable[songID] {
		return "", nil, errors.New("歌曲已不在当前列表中")
	}
	queue := make([]string, 0, len(playable))
	for _, id := range ids {
		if playable[id] {
			delete(playable, id)
			queue = append(queue, id)
		}
	}
	return songID, queue, nil
}
