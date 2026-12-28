package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"muses/mygo-client/internal/contract"
	meta "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/preferences"
)

// 保存原始标签头及修改后文件摘要。撤销时只替换头部，并核对音频与曲库是否被其他程序修改过。
type desktopHistory struct {
	Journal       string
	Before, After songRow
	Header        []byte
	Prefix        int64
	Digest        string
	Fields        []string
}

func historyFile(journal, id string) string {
	return filepath.Join(appDataDirectory(), "native-history", fmt.Sprintf("%x.json", sha256.Sum256([]byte(journal+"\x00"+id))))
}
func writeDesktopSong(ctx context.Context, journal string, m *desktopMatch, fields []string) error {
	if len(fields) == 0 {
		return changedScrape
	}
	before := m.row
	after := before
	c := contract.ScrapeChanges{}
	v := m.view
	var cover []byte
	for _, f := range fields {
		if !slices.Contains(v.Available, f) {
			return changedScrape
		}
		switch f {
		case "title":
			after.Title = v.ResolvedTitle
			after.MetaTitle = optionalText("scrape")
			c.Title = &after.Title
		case "artist":
			after.Artist = optionalText(v.ResolvedArtist)
			after.MetaArtist = optionalText("scrape")
			c.Artist = &v.ResolvedArtist
		case "album":
			after.AlbumTitle = optionalText(v.ResolvedAlbum)
			after.MetaAlbum = optionalText("scrape")
			c.Album = &v.ResolvedAlbum
		case "lyrics":
			if v.SelectedLyrics < 0 || v.SelectedLyrics >= len(m.lyrics) {
				return changedScrape
			}
			after.Lyrics = optionalText(m.lyrics[v.SelectedLyrics])
			after.LyricsSource = optionalText("scrape")
			after.LyricsFormat = optionalText("lrc")
			c.Lyrics = &after.Lyrics.String
		case "cover":
			if v.SelectedCover < 0 || v.SelectedCover >= len(v.Covers) {
				return changedScrape
			}
			url := v.Covers[v.SelectedCover].URL
			cover, _ = downloadRemoteCover(ctx, []string{url}, c)
			uri, ok := storePlaybackCover(cover)
			if !ok {
				return errors.New("封面下载失败，请重试或取消勾选封面")
			}
			after.CoverURI = optionalText(uri)
			after.MetaCover = optionalText("scrape")
			c.CoverUri = &uri
		default:
			return changedScrape
		}
	}
	plan := meta.DownloadTagPlan(c, cover)
	if plan.Error != nil || plan.Edits == nil || len(cover) > 0 && plan.Mime == nil {
		return errors.New("无法生成安全的标签写入方案")
	}
	for _, text := range plan.Edits {
		if strings.ContainsRune(text, 0) {
			return os.ErrInvalid
		}
	}
	h := desktopHistory{Journal: journal, Before: before, After: after, Fields: fields}
	if err := h.replace(ctx, false, plan, cover); err != nil {
		return err
	}
	finish, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := h.record(finish); err != nil {
		return fmt.Errorf("已保存文件和恢复副本，写入历史失败：%w", err)
	}
	_, err := scrapeQueueEdit(finish, "remove", []string{before.ID})
	return err
}
func (h *desktopHistory) record(ctx context.Context) error {
	return patchDesktopSettings(ctx, func(path string) (preferences.Snapshot, error) {
		const key = "scrape_rollback_journal"
		const archive = "scrape_rollback_history"
		p, err := preferences.Load(path, key, archive)
		if err != nil {
			return nil, err
		}
		var journal contract.RollbackJournal
		var history []string
		if raw := p.String(archive); raw != "" && json.Unmarshal([]byte(raw), &history) != nil {
			return nil, changedScrape
		}
		if raw := p.String(key); raw != "" {
			if json.Unmarshal([]byte(raw), &journal) != nil {
				return nil, changedScrape
			}
			if journal.JournalId != h.Journal {
				history = append([]string{raw}, history...)
				journal.Entries = nil
			}
		}
		journal.Version = 1
		journal.JournalId = h.Journal
		var snapshot contract.RollbackSongSnapshot
		raw, err := json.Marshal(h.Before.domain())
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &snapshot); err != nil {
			return nil, err
		}
		journal.Entries = append(journal.Entries, contract.RollbackEntry{SongId: h.Before.ID, SongBefore: snapshot, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), ChangedFields: &h.Fields, FileSaved: true, FileSnapshotKnown: true, CoverWritten: slices.Contains(h.Fields, "cover")})
		saved, err := json.Marshal(journal)
		if err != nil {
			return nil, err
		}
		old, err := json.Marshal(history[:min(len(history), 19)])
		if err != nil {
			return nil, err
		}
		return preferences.Snapshot{key: string(saved), archive: string(old)}, nil
	})
}
func (h *desktopHistory) replace(ctx context.Context, undo bool, plan contract.TagPlan, art []byte) error {
	row, next := h.Before, h.After
	if undo {
		row, next = next, row
	}
	current, err := scrapeSong(ctx, row.ID)
	if err != nil {
		return err
	}
	if current != row {
		return changedScrape
	}
	var src *os.File
	var dav *davStream
	var etag, original string
	switch row.SourceType {
	case "LOCAL":
		var root string
		err = withLibrary(ctx, false, func(tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, "SELECT path FROM sources WHERE id=? AND type='LOCAL'", row.SourceID).Scan(&root)
		})
		if err != nil {
			return err
		}
		actual, e := filepath.EvalSymlinks(row.Path)
		if e != nil {
			return e
		}
		parent, e := filepath.EvalSymlinks(root)
		if e != nil || !filepath.IsAbs(row.Path) || !pathWithin(actual, parent) || !strings.EqualFold(actual, filepath.Clean(row.Path)) {
			return errors.New("歌曲已离开原目录")
		}
		src, err = os.Open(row.Path)
		if err != nil {
			return err
		}
	case "WEBDAV":
		davCredentials.RLock()
		defer davCredentials.RUnlock()
		dav, err = desktopDAV(ctx, row)
		if err != nil {
			return err
		}
		resp, e := dav.request(ctx, "GET", "", "")
		if e != nil {
			return e
		}
		defer resp.Body.Close()
		etag = resp.Header.Get("ETag")
		if resp.StatusCode != 200 || !strings.HasPrefix(etag, "\"") || !strings.HasSuffix(etag, "\"") || resp.ContentLength <= 0 || resp.ContentLength > 4<<30 {
			return errors.New("WebDAV 缺少可靠的文件版本或长度，已停止覆盖")
		}
		src, err = os.CreateTemp("", "muses-read-*")
		if err != nil {
			return err
		}
		defer os.Remove(src.Name())
		digest := sha256.New()
		if _, err = io.CopyN(io.MultiWriter(src, digest), resp.Body, resp.ContentLength); err == nil {
			original = fmt.Sprintf("%x", digest.Sum(nil))
			_, err = src.Seek(0, 0)
		}
		if err != nil {
			src.Close()
			return err
		}
	default:
		return errors.New("此音源不支持写回")
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return os.ErrInvalid
	}
	dst, err := os.CreateTemp(filepath.Dir(src.Name()), ".muses-tags-*")
	if err != nil {
		return err
	}
	defer os.Remove(dst.Name())
	defer dst.Close()
	hash := sha256.New()
	out := io.MultiWriter(dst, hash)
	if undo {
		if h.Prefix <= 0 || h.Prefix >= info.Size() {
			return changedScrape
		}
		if _, err = io.Copy(hash, src); err != nil {
			return err
		}
		if fmt.Sprintf("%x", hash.Sum(nil)) != h.Digest {
			return changedScrape
		}
		if _, err = src.Seek(h.Prefix, 0); err != nil {
			return err
		}
		if _, err = dst.Write(h.Header); err != nil {
			return err
		}
		if _, err = io.Copy(dst, src); err != nil {
			return err
		}
	} else {
		reader := bufio.NewReader(src)
		var header []byte
		switch strings.ToLower(filepath.Ext(row.Path)) {
		case ".mp3":
			header = downloadMP3Header(reader, plan, art)
		case ".flac":
			header = downloadFLACHeader(reader, plan, art)
		}
		if len(header) == 0 || len(header) > maxLocalHeader {
			return errors.New("仅支持可安全写入的 MP3 和 FLAC 标签，原文件未修改")
		}
		offset, e := src.Seek(0, 1)
		if e != nil {
			return e
		}
		offset -= int64(reader.Buffered())
		if offset < 0 || offset > maxLocalHeader || offset >= info.Size() {
			return os.ErrInvalid
		}
		h.Header = make([]byte, offset)
		if _, err = src.ReadAt(h.Header, 0); err != nil {
			return err
		}
		h.Prefix = int64(len(header))
		if _, err = out.Write(header); err != nil {
			return err
		}
		if _, err = io.CopyN(out, reader, info.Size()-offset); err != nil {
			return err
		}
		h.Digest = fmt.Sprintf("%x", hash.Sum(nil))
		path := historyFile(h.Journal, row.ID)
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		b, e := json.Marshal(h)
		if e != nil {
			return e
		}
		if err = writePlayerBytes(path, b, os.Rename); err != nil {
			return err
		}
	}
	if err = dst.Sync(); err != nil {
		return err
	}
	src.Close()
	if err = ctx.Err(); err != nil {
		return err
	}
	if dav != nil {
		if e := putTaggedFile(ctx, dav, dst, etag); e != nil {
			if undo {
				return e
			}
			id, err := randomLocalSourceID()
			if err != nil {
				return err
			}
			task := contract.PendingScrapeUpload{Id: id, SongId: row.ID, SourceId: row.SourceID, Url: row.Path, Title: row.Title, OriginalHash: original, Error: new(e.Error())}
			for _, f := range h.Fields {
				switch f {
				case "title":
					task.Metadata.Title = &next.Title
				case "artist":
					task.Metadata.Artist = &next.Artist.String
				case "album":
					task.Metadata.Album = &next.AlbumTitle.String
				case "cover":
					task.Metadata.CoverUri = &next.CoverURI.String
				case "lyrics":
					task.Metadata.Lyrics = &next.Lyrics.String
					task.Metadata.LyricsFormat = &next.LyricsFormat.String
				}
			}
			if _, err = pendingCommand("prepare", id, map[string]any{"task": task, "file": dst.Name(), "extension": strings.TrimPrefix(filepath.Ext(row.Path), ".")}); err != nil {
				return errors.Join(e, err)
			}
			return fmt.Errorf("已保留待补传文件：%w", e)
		}
		dav.cache.invalidate()
	} else {
		if err = dst.Close(); err != nil {
			return err
		}
	}
	// 事务内复核曲库版本，本地文件只在同一卷中替换。
	finish, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return withLibrary(finish, true, func(tx *sql.Tx) error {
		r, ok, e := loadSongRow(finish, tx, row.ID)
		if e != nil {
			return e
		}
		if !ok || r != row {
			return changedScrape
		}
		if e = upsertSong(finish, tx, next); e != nil {
			return e
		}
		if dav == nil {
			check, e := os.Lstat(row.Path)
			if e != nil || !os.SameFile(info, check) || info.Size() != check.Size() || !info.ModTime().Equal(check.ModTime()) {
				return changedScrape
			}
			return os.Rename(dst.Name(), row.Path)
		}
		return nil
	})
}

func (s *scrapeService) history(ctx context.Context, a scrapeRequest, out any) error {
	batches, err := readScrapeBatches(ctx)
	if err != nil {
		return err
	}
	list := scrapeHistory{Batches: batches, Version: 1}
	load := func(journal, id string) (*desktopHistory, error) {
		raw, e := os.ReadFile(historyFile(journal, id))
		if errors.Is(e, os.ErrNotExist) {
			return nil, errors.New("旧历史没有原始标签头，无法安全撤销")
		}
		if e != nil {
			return nil, e
		}
		var h desktopHistory
		if json.Unmarshal(raw, &h) != nil || h.Journal != journal || h.After.ID != id || h.Before.ID != id || h.Before.Path != h.After.Path || h.Before.SourceID != h.After.SourceID {
			return nil, changedScrape
		}
		return &h, nil
	}
	switch a.Action {
	case "history":
		return desktopReply(out, list)
	case "historyPreview":
		h, e := load(a.JournalID, a.ID)
		s.preview = nil
		if e != nil {
			return desktopReply(out, scrapeHistoryPreview{Blocker: e.Error()})
		}
		s.token++
		s.preview = h
		p := scrapeHistoryPreview{Token: s.token, HistoricalLyrics: h.Before.Lyrics.String, FileSnapshotKnown: true}
		current, e := scrapeSong(ctx, a.ID)
		if e != nil {
			return e
		}
		if current != h.After {
			p.Blocker = changedScrape.Error()
		}
		for _, f := range h.Fields {
			switch f {
			case "title":
				p.Changes = append(p.Changes, historyChange{"标题", current.Title, h.Before.Title})
			case "artist":
				p.Changes = append(p.Changes, historyChange{"歌手", current.Artist.String, h.Before.Artist.String})
			case "album":
				p.Changes = append(p.Changes, historyChange{"专辑", current.AlbumTitle.String, h.Before.AlbumTitle.String})
			case "lyrics":
				p.Changes = append(p.Changes, historyChange{"歌词", fmt.Sprintf("%d 字", len([]rune(current.Lyrics.String))), fmt.Sprintf("%d 字", len([]rune(h.Before.Lyrics.String)))})
			case "cover":
				p.CoverDescription = "恢复原文件的封面标签"
			}
		}
		return desktopReply(out, p)
	case "restoreHistory":
		if s.preview == nil || a.Token != s.token {
			return changedScrape
		}
		if err = s.preview.replace(ctx, true, contract.TagPlan{}, nil); err != nil {
			return err
		}
		s.preview = nil
		list.Message = "标签已恢复"
		return desktopReply(out, list)
	case "undo":
		for _, batch := range batches {
			if batch.ID != a.ID {
				continue
			}
			for _, item := range batch.Songs {
				h, e := load(a.ID, item.ID)
				if e != nil {
					return e
				}
				if e = h.replace(ctx, true, contract.TagPlan{}, nil); e != nil {
					return e
				}
			}
			s.batch = scrapeSnapshot{Stage: "queue", Revision: s.batch.Revision + 1}
			s.batch.QueueIDs, err = scrapeQueueEdit(ctx, "list", nil)
			if err != nil {
				return err
			}
			return desktopReply(out, s.batch)
		}
	}
	return changedScrape
}
