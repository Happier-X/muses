package main

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

var librarySearchPages = struct {
	sync.Mutex
	next  int64
	order []string
	items map[string][]string
}{items: map[string][]string{}}

const maxLibrarySearchPages = 12

// 编号列表只读。重复搜索保留独立页面编号，共享顺序相同的快照。
func registerLibrarySearchPage(ids []string) string {
	librarySearchPages.Lock()
	defer librarySearchPages.Unlock()
	librarySearchPages.next++
	id := "library:" + strconv.FormatInt(librarySearchPages.next, 10)
	for _, previous := range librarySearchPages.items {
		if slices.Equal(previous, ids) {
			ids = previous
			break
		}
	}
	librarySearchPages.items[id] = ids
	librarySearchPages.order = append(librarySearchPages.order, id)
	for len(librarySearchPages.order) > maxLibrarySearchPages {
		oldest := librarySearchPages.order[0]
		librarySearchPages.order = librarySearchPages.order[1:]
		delete(librarySearchPages.items, oldest)
	}
	return id
}

// SQLite 的 lower 只转换 ASCII。汉字、数字和普通英文可以直接在库内做字面匹配，
// 遇到其他文字或可能由 İ、K 映射而来的 i、k，仍用 Go 的 Unicode 规则。
func groupSearchConditions(term string) (album, artist string, args []any) {
	fold := false
	for _, r := range term {
		switch {
		case r == 'i' || r == 'k':
			return "", "", nil
		case 'a' <= r && r <= 'z':
			fold = true
		case r > unicode.MaxASCII && !unicode.Is(unicode.Han, r):
			return "", "", nil
		}
	}
	if fold {
		return " WHERE instr(lower(title),?1) OR instr(lower(artist),?1)", " WHERE instr(lower(name),?1)", []any{term}
	}
	return " WHERE instr(title,?1) OR instr(artist,?1)", " WHERE instr(name,?1)", []any{term}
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
		var err error
		page.Songs, err = readSongs(ctx, tx, "search", term)
		if err != nil {
			return err
		}

		albumFilter, artistFilter, args := groupSearchConditions(lowerTerm)
		albumRows, err := tx.QueryContext(ctx, "SELECT id,title,coalesce(artist,''),songCount FROM albums"+albumFilter+" ORDER BY title COLLATE NOCASE ASC", args...)
		if err != nil {
			return err
		}
		var album collection
		for albumRows.Next() {
			if err := albumRows.Scan(&album.ID, &album.Title, &album.Artist, &album.SongCount); err != nil {
				albumRows.Close()
				return err
			}
			if albumFilter != "" || strings.Contains(strings.ToLower(album.Title), lowerTerm) || strings.Contains(strings.ToLower(album.Artist), lowerTerm) {
				albums = append(albums, album)
			}
		}
		if err := albumRows.Err(); err != nil {
			albumRows.Close()
			return err
		}
		albumRows.Close()

		artistRows, err := tx.QueryContext(ctx, "SELECT id,name,songCount FROM artists"+artistFilter+" ORDER BY name COLLATE NOCASE ASC", args...)
		if err != nil {
			return err
		}
		var artist collection
		for artistRows.Next() {
			if err := artistRows.Scan(&artist.ID, &artist.Name, &artist.SongCount); err != nil {
				artistRows.Close()
				return err
			}
			if artistFilter != "" || strings.Contains(strings.ToLower(artist.Name), lowerTerm) {
				artists = append(artists, artist)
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
	if err := ctx.Err(); err != nil {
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
