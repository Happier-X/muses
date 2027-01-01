package main

import (
	"context"
	"crypto/rand"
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
	Online, Saved          map[string]string
	Quality                string
	Restore                bool
	Song                   *contract.Song
	Tags                   *contract.PlaybackTags
	Track                  *contract.DownloadTrack
	Target                 *contract.DownloadTarget
	Receipt                *contract.SavedDownload
	Lyrics                 *string
	SourceID, Path         string
	Changes                *contract.ScrapeChanges
	Pending                *contract.PendingScrapeMetadata
	Written                bool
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
	if q.Cmd == "commitDownload" {
		if q.Track == nil || q.Target == nil || q.Receipt == nil {
			return nil, errors.New("缺少下载结果")
		}
		q.Song = identity.DownloadSong(*q.Track, *q.Target, *q.Receipt, q.Lyrics)
		if q.Song == nil {
			return false, nil
		}
		q.Cmd = "saveSong"
	}
	if err := ensureLibraryDatabase(ctx, path); err != nil {
		return nil, err
	}
	write := q.Cmd == "commitPlaybackTags" || q.Cmd == "commitUpload" || q.Cmd == "commitWritten" || q.Cmd == "saveSong" || q.Cmd == "saveSource" || q.Cmd == "deleteSource" || q.Cmd == "removeSongs"
	var result any = true
	err := withLibraryFile(ctx, path, write, func(tx *sql.Tx) error {
		var err error
		switch q.Cmd {
		case "commitWritten", "commitUpload":
			var path *string
			path, err = q.commitWritten(ctx, tx)
			if q.Cmd == "commitUpload" {
				result = path
			} else {
				result = path != nil
			}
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
		case "playbackInfo":
			// 封面和最近播放记录不使用歌词。禁止将此投影当作完整歌曲回写。
			var row songRow
			err = tx.QueryRowContext(ctx, `SELECT id,sourceId,sourceType,path,title,artist,albumTitle,durationMs,durationSec,coverUri,metaCover
 FROM songs WHERE id=?`, q.ID).Scan(&row.ID, &row.SourceID, &row.SourceType, &row.Path, &row.Title, &row.Artist,
				&row.AlbumTitle, &row.DurationMs, &row.DurationSec, &row.CoverURI, &row.MetaCover)
			if errors.Is(err, sql.ErrNoRows) {
				result = nil
				return nil
			}
			result = row.domain()
		case "commitPlaybackTags":
			row, ok, e := loadSongRow(ctx, tx, q.ID)
			result = false
			if e != nil || !ok || row.Missing || row.SourceType == "ONLINE" || row.SourceID != q.SourceID || row.Path != q.Path || q.Tags == nil {
				return e
			}
			next := libraryRow(identity.ScanPlaybackTags(row.domain(), *q.Tags, songTagsVersion))
			if next != row {
				result = true
				return upsertSong(ctx, tx, next)
			}
		case "song", "playable":
			var row songRow
			var ok bool
			row, ok, err = loadSongRow(ctx, tx, q.ID)
			result = nil
			if ok && (!row.Missing || q.Cmd == "song") {
				result = row.domain()
			}
		case "playback":
			result, err = q.playback(ctx, tx)
		case "songs", "queue", "scrapeSongs":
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
		case "matches", "duplicatePrompt":
			// 同一次曲库快照内统计全部版本。旧宿主仍可通过 matches 读取全部编号。
			rows, e := tx.QueryContext(ctx, "SELECT id,title,coalesce(artist,'') FROM songs WHERE missing=0 AND sourceType!='ONLINE' ORDER BY title COLLATE NOCASE")
			if e != nil {
				return e
			}
			defer rows.Close()
			ids := []string{}
			var count int32
			key := identity.SongIdentity(q.Title)
			for rows.Next() {
				var id, title, artist string
				if e = rows.Scan(&id, &title, &artist); e != nil {
					return e
				}
				if id == q.ID || key != "" && key == identity.SongIdentity(title) && identity.SameArtists(q.Artist, artist) {
					count++
					if q.Cmd == "matches" || len(ids) < contract.DuplicatePreviewLimit {
						ids = append(ids, id)
					}
				}
			}
			switch {
			case q.Cmd == "matches":
				result = ids
			case count == 0:
				result = nil
			default:
				result = contract.DownloadLibraryDuplicate{Id: rand.Text(), Title: q.Title, Quality: q.Quality, Count: count, SongIds: ids}
			}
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

// 普通播放优先使用本次选择的在线版本，冷启动恢复则优先使用曲库。
// 候选曲目的歌词保留在宿主，只有选中曲库记录时才需要传回歌曲。
func (q repositoryRequest) playback(ctx context.Context, tx *sql.Tx) ([]contract.PlaybackChoice, error) {
	local, err := q.songs(ctx, tx)
	if err != nil {
		return nil, err
	}
	library := make(map[string]*contract.Song, len(local))
	for i := range local {
		library[local[i].Id] = &local[i]
	}
	out := make([]contract.PlaybackChoice, 0, len(q.IDs))
	for _, id := range q.IDs {
		item := contract.PlaybackChoice{ID: id}
		path, online := q.Online[id]
		if song := library[id]; song != nil && (q.Restore || !online) {
			if !q.Restore && song.SourceType == contract.SourceTypeOnline {
				song.Path = identity.PlaybackPath(song.Path, q.Quality)
			}
			item.Local = song
		} else {
			if !online {
				var ok bool
				path, ok = q.Saved[id]
				if !ok || q.Restore {
					continue
				}
				item.Saved = true
			}
			if !q.Restore {
				if next := identity.PlaybackPath(path, q.Quality); next != path {
					item.Path = &next
				}
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// 普通写回核对文件路径。补传任务沿用曲目编号与音源编号核对，返回当前路径供播放缓存失效。
func (q repositoryRequest) commitWritten(ctx context.Context, tx *sql.Tx) (*string, error) {
	upload := q.Cmd == "commitUpload"
	if q.ID == "" || upload && q.Pending == nil || !upload && q.Changes == nil {
		return nil, errors.New("缺少写回信息")
	}
	var c contract.ScrapeChanges
	if upload {
		p := q.Pending
		c = contract.ScrapeChanges{Title: p.Title, Artist: p.Artist, Album: p.Album, CoverUri: p.CoverUri, Lyrics: p.Lyrics}
		if p.Lyrics != nil {
			c.LyricsFormat = libraryFormats.read(textColumn(p.LyricsFormat))
		}
	} else {
		c = *q.Changes
	}
	r := libraryRow(identity.ApplyWritten(contract.Song{}, c, upload || q.Written))
	var path string
	err := tx.QueryRowContext(ctx, `UPDATE songs SET
 title=coalesce(?,title),artist=coalesce(?,artist),albumTitle=coalesce(?,albumTitle),
 metaTitle=coalesce(?,metaTitle),metaArtist=coalesce(?,metaArtist),metaAlbum=coalesce(?,metaAlbum),
 coverUri=CASE WHEN ? THEN ? ELSE coverUri END,metaCover=coalesce(?,metaCover),
 lyrics=coalesce(?,lyrics),lyricsSource=coalesce(?,lyricsSource),lyricsFormat=CASE WHEN ? THEN ? ELSE lyricsFormat END
 WHERE id=? AND sourceId=? AND (? OR path=?) RETURNING path`, c.Title, r.Artist, r.AlbumTitle, r.MetaTitle, r.MetaArtist, r.MetaAlbum,
		r.MetaCover.Valid, r.CoverURI, r.MetaCover, r.Lyrics, r.LyricsSource, c.LyricsFormat != nil || upload && c.Lyrics != nil, r.LyricsFormat, q.ID, q.SourceID, upload, q.Path).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &path, nil
}

// 按传入顺序恢复队列。普通查询仍能取得标记丢失的记录，播放请求跳过它们。
func (q repositoryRequest) songs(ctx context.Context, tx *sql.Tx) ([]contract.Song, error) {
	ordered := []string{}
	seen := map[string]bool{}
	for _, id := range q.IDs {
		if _, online := q.Online[id]; q.Cmd == "playback" && !q.Restore && online {
			continue
		}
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
		columns := songRowColumns
		if q.Cmd == "scrapeSongs" {
			// 队列显示与历史标签不需要整库歌词。写入前按编号重新读取文件及快照信息。
			columns = "id,title,artist"
		} else if q.Cmd == "playback" {
			// 本地歌词在播放时按需读取，避免将整条队列的歌词送过 JNI。
			columns = "id,sourceId,sourceType,path,title,artist,albumTitle,durationMs,durationSec,coverUri,CASE WHEN sourceType='ONLINE' THEN lyrics END"
		}
		stmt := "SELECT " + columns + " FROM songs WHERE id IN (?" + strings.Repeat(",?", len(args)-1) + ")"
		if q.Cmd == "queue" || q.Cmd == "playback" && !q.Restore {
			stmt += " AND missing=0"
		}
		rows, err := tx.QueryContext(ctx, stmt, args...)
		if err != nil {
			return nil, err
		}
		byID := map[string]contract.Song{}
		for rows.Next() {
			var r songRow
			var e error
			if q.Cmd == "scrapeSongs" {
				e = rows.Scan(&r.ID, &r.Title, &r.Artist)
			} else if q.Cmd == "playback" {
				e = rows.Scan(&r.ID, &r.SourceID, &r.SourceType, &r.Path, &r.Title, &r.Artist, &r.AlbumTitle, &r.DurationMs, &r.DurationSec, &r.CoverURI, &r.Lyrics)
			} else {
				r, e = scanSongRow(rows.Scan)
			}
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
