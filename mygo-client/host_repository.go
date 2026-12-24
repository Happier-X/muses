package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"

	"muses/mygo-client/internal/contract"
	identity "muses/mygo-client/internal/metadata"
)

// 系统应用上下文在创建时登记曲库位置，后台服务不能依赖当前活动窗口。
var androidDatabase atomic.Pointer[string]

func hostDatabasePath() string {
	if runtime.GOOS == "android" {
		if p := androidDatabase.Load(); p != nil {
			return *p
		}
		return ""
	}
	return filepath.Join(appDataDirectory(), "muses.db")
}

type enumCodec[T ~string] struct {
	from map[string]T
	to   map[T]string
}

func codecFor[T ~string]() enumCodec[T] {
	var zero T
	c := enumCodec[T]{map[string]T{}, map[T]string{}}
	for _, model := range contract.Models {
		if model.Value != zero {
			continue
		}
		for _, o := range model.Options {
			c.from[o.Wire] = T(o.Name)
			c.to[T(o.Name)] = o.Wire
		}
		return c
	}
	panic("缺少曲库字段定义")
}

var (
	libraryFormats       = codecFor[contract.LyricsFormat]()
	libraryLyricsSources = codecFor[contract.LyricsSource]()
	libraryMetaSources   = codecFor[contract.MetaFieldSource]()
)

func (c enumCodec[T]) read(v sql.NullString) *T {
	if e, ok := c.from[v.String]; ok && v.Valid {
		return &e
	}
	return nil
}
func (c enumCodec[T]) write(v *T) sql.NullString {
	if v == nil {
		return sql.NullString{}
	}
	s, ok := c.to[*v]
	return sql.NullString{String: s, Valid: ok}
}
func textPtr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	return &v.String
}
func textColumn(v *string) sql.NullString {
	if v == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *v, Valid: true}
}
func librarySourceType(v string) contract.SourceType {
	switch t := contract.SourceType(v); t {
	case contract.SourceTypeWebdav, contract.SourceTypeOnline:
		return t
	default:
		return contract.SourceTypeLocal
	}
}
func (r songRow) domain() contract.Song {
	s := contract.Song{Id: r.ID, SourceId: r.SourceID, SourceType: librarySourceType(r.SourceType), Path: r.Path, Title: r.Title,
		Artist: textPtr(r.Artist), Album: textPtr(r.AlbumTitle), DurationMs: r.DurationMs, DurationSec: r.DurationSec,
		CoverUri: textPtr(r.CoverURI), Lyrics: textPtr(r.Lyrics), LyricsFormat: libraryFormats.read(r.LyricsFormat),
		LyricsSource: libraryLyricsSources.read(r.LyricsSource), TagsVersion: int32(r.TagsVersion), AudioQuality: textPtr(r.AudioQuality)}
	meta := contract.MetaSources{Title: libraryMetaSources.read(r.MetaTitle), Artist: libraryMetaSources.read(r.MetaArtist),
		Album: libraryMetaSources.read(r.MetaAlbum), Cover: libraryMetaSources.read(r.MetaCover)}
	if meta != (contract.MetaSources{}) {
		s.MetaSources = &meta
	}
	return s
}
func libraryRow(s contract.Song) songRow {
	r := songRow{ID: s.Id, SourceID: s.SourceId, SourceType: string(s.SourceType), Path: s.Path, Title: s.Title,
		Artist: textColumn(s.Artist), AlbumTitle: textColumn(s.Album), DurationMs: s.DurationMs, DurationSec: s.DurationSec,
		CoverURI: textColumn(s.CoverUri), Lyrics: textColumn(s.Lyrics), LyricsFormat: libraryFormats.write(s.LyricsFormat),
		LyricsSource: libraryLyricsSources.write(s.LyricsSource), TagsVersion: int(s.TagsVersion), AudioQuality: textColumn(s.AudioQuality)}
	if m := s.MetaSources; m != nil {
		r.MetaTitle = libraryMetaSources.write(m.Title)
		r.MetaArtist = libraryMetaSources.write(m.Artist)
		r.MetaAlbum = libraryMetaSources.write(m.Album)
		r.MetaCover = libraryMetaSources.write(m.Cover)
	}
	return r
}

type repositoryRequest struct {
	Cmd, ID, Title, Artist string
	IDs                    []string
	Song                   *contract.Song
	Source                 *contract.Source
}

func repositoryReply(ctx context.Context, path string, data []byte) []byte {
	var q repositoryRequest
	if len(data) > 16<<20 || json.Unmarshal(data, &q) != nil {
		return []byte(`{"error":"无效的曲库请求"}`)
	}
	value, err := q.execute(ctx, path)
	if err != nil {
		payload, _ := json.Marshal(map[string]string{"error": err.Error()})
		return payload
	}
	out, _ := json.Marshal(map[string]any{"value": value})
	return out
}

func (q repositoryRequest) execute(ctx context.Context, path string) (any, error) {
	if err := ensureLibraryDatabase(ctx, path); err != nil {
		return nil, err
	}
	write := q.Cmd == "saveSong" || q.Cmd == "saveSource" || q.Cmd == "deleteSource" || q.Cmd == "removeSongs"
	var result any = true
	err := withLibraryFile(ctx, path, write, func(tx *sql.Tx) error {
		var err error
		switch q.Cmd {
		case "saveSong":
			if q.Song == nil || q.Song.Id == "" {
				return errors.New("缺少歌曲编号")
			}
			return upsertSong(ctx, tx, libraryRow(*q.Song))
		case "saveSource":
			s := q.Source
			if s == nil || s.Id == "" {
				return errors.New("缺少音源编号")
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO sources(id,name,type,url,path,username,createdAt,updatedAt) VALUES(?,?,?,?,?,?,?,?)
    ON CONFLICT(id) DO UPDATE SET name=excluded.name,type=excluded.type,url=excluded.url,path=excluded.path,
    username=excluded.username,createdAt=excluded.createdAt,updatedAt=excluded.updatedAt`, s.Id, s.Name, s.Type, s.Url, s.Path, s.Username, s.CreatedAt, s.UpdatedAt)
		case "deleteSource":
			_, err = tx.ExecContext(ctx, "DELETE FROM sources WHERE id=?", q.ID)
		case "sources", "source":
			stmt := "SELECT id,name,type,url,path,username,createdAt,updatedAt FROM sources"
			var args []any
			if q.Cmd == "source" {
				stmt += " WHERE id=?"
				args = append(args, q.ID)
			}
			rows, e := tx.QueryContext(ctx, stmt+" ORDER BY createdAt", args...)
			if e != nil {
				return e
			}
			defer rows.Close()
			sources := []contract.Source{}
			for rows.Next() {
				var s contract.Source
				var kind string
				if e = rows.Scan(&s.Id, &s.Name, &kind, &s.Url, &s.Path, &s.Username, &s.CreatedAt, &s.UpdatedAt); e != nil {
					return e
				}
				s.Type = librarySourceType(kind)
				sources = append(sources, s)
			}
			result = sources
			return rows.Err()
		case "song", "playable":
			var row songRow
			var ok bool
			row, ok, err = loadSongRow(ctx, tx, q.ID)
			result = nil
			if ok && (!row.Missing || q.Cmd == "song") {
				result = row.domain()
			}
		case "songs", "queue":
			result, err = q.songs(ctx, tx)
		case "untagged", "visible", "removeSongs":
			stmt := "SELECT id FROM songs WHERE missing=0"
			var args []any
			if q.Cmd == "untagged" {
				stmt += " AND tagsVersion<1"
			}
			if q.Cmd == "removeSongs" {
				if q.ID == "" {
					return errors.New("缺少音源编号")
				}
				stmt = "SELECT id FROM songs WHERE sourceId=?"
				args = append(args, q.ID)
			}
			rows, e := tx.QueryContext(ctx, stmt, args...)
			if e != nil {
				return e
			}
			defer rows.Close()
			ids := []string{}
			for rows.Next() {
				var id string
				if e = rows.Scan(&id); e != nil {
					return e
				}
				ids = append(ids, id)
			}
			if e = rows.Err(); e != nil {
				return e
			}
			result = ids
			if q.Cmd == "removeSongs" {
				_, err = tx.ExecContext(ctx, "DELETE FROM songs WHERE sourceId=?", q.ID)
			}
		case "matches":
			// 只扫描身份字段，避免把整库歌词和封面装入宿主。
			rows, e := tx.QueryContext(ctx, "SELECT id,title,coalesce(artist,'') FROM songs WHERE missing=0 AND sourceType!='ONLINE' ORDER BY title COLLATE NOCASE")
			if e != nil {
				return e
			}
			defer rows.Close()
			ids := []string{}
			key := identity.SongIdentity(q.Title)
			for rows.Next() {
				var id, title, artist string
				if e = rows.Scan(&id, &title, &artist); e != nil {
					return e
				}
				if id == q.ID || key != "" && key == identity.SongIdentity(title) && identity.SameArtists(q.Artist, artist) {
					ids = append(ids, id)
				}
			}
			result = ids
			return rows.Err()
		case "ordered":
			rows, e := tx.QueryContext(ctx, "SELECT id FROM songs WHERE missing=0 ORDER BY title COLLATE NOCASE")
			if e != nil {
				return e
			}
			defer rows.Close()
			ids := []string{}
			for rows.Next() {
				var id string
				if e = rows.Scan(&id); e != nil {
					return e
				}
				ids = append(ids, id)
			}
			result = ids
			return rows.Err()
		default:
			return errors.New("未知的曲库操作")
		}
		return err
	})
	return result, err
}

// 按传入顺序恢复队列。普通查询仍能取得标记丢失的记录，播放请求跳过它们。
func (q repositoryRequest) songs(ctx context.Context, tx *sql.Tx) ([]contract.Song, error) {
	ordered := []string{}
	seen := map[string]bool{}
	for _, id := range q.IDs {
		if !seen[id] {
			seen[id] = true
			ordered = append(ordered, id)
		}
	}
	result := []contract.Song{}
	for start := 0; start < len(ordered); start += 900 {
		chunk := ordered[start:min(start+900, len(ordered))]
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		stmt := "SELECT " + songRowColumns + " FROM songs WHERE id IN (?" + strings.Repeat(",?", len(args)-1) + ")"
		if q.Cmd == "queue" {
			stmt += " AND missing=0"
		}
		rows, err := tx.QueryContext(ctx, stmt, args...)
		if err != nil {
			return nil, err
		}
		byID := map[string]contract.Song{}
		for rows.Next() {
			r, e := scanSongRow(rows.Scan)
			if e != nil {
				rows.Close()
				return nil, e
			}
			byID[r.ID] = r.domain()
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		for _, id := range chunk {
			if s, ok := byID[id]; ok {
				result = append(result, s)
			}
		}
	}
	return result, nil
}

type hostSourceStore struct {
	ctx  context.Context
	path string
}

func (s hostSourceStore) ReadSource(id string) (*contract.Source, error) {
	v, e := (repositoryRequest{Cmd: "source", ID: id}).execute(s.ctx, s.path)
	if e != nil {
		return nil, e
	}
	rows := v.([]contract.Source)
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}
func (s hostSourceStore) WriteSource(id string, src *contract.Source) error {
	q := repositoryRequest{Cmd: "saveSource", Source: src, ID: id}
	if src == nil {
		q.Cmd = "deleteSource"
	}
	_, err := q.execute(s.ctx, s.path)
	return err
}
