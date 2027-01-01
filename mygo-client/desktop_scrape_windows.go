package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"muses/mygo-client/internal/contract"
	meta "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/preferences"
)

type scrapeRequest struct {
	Action, ID, Field, Value, Title, Artist, Album, JournalID string
	Revision, Token                                           int64
	Checked                                                   bool
	Selected, Queue                                           []string
	Fields                                                    map[string][]string
	Index, Seq                                                int
	singleReviewAI
}
type desktopMatch struct {
	row    songRow
	view   singleReviewState
	lyrics []string
}
type scrapeService struct {
	sync.Mutex
	lookup       providerLookup
	root         string
	batch        scrapeSnapshot
	matches      map[string]*desktopMatch
	review       *desktopMatch
	reviewSearch *reviewSearch
	stop         context.CancelFunc
	token        int64
	preview      *desktopHistory
}

var nativeScrape = scrapeService{lookup: queryCatalog}
var changedScrape = errors.New("刮削内容已变化，请重新打开")

func scrapeSong(ctx context.Context, id string) (row songRow, err error) {
	err = withLibrary(ctx, false, func(tx *sql.Tx) error {
		r, ok, e := loadSongRow(ctx, tx, id)
		if e != nil {
			return e
		}
		if !ok || r.Missing || r.SourceType == "ONLINE" {
			return errors.New("曲目已失效")
		}
		row = r
		return nil
	})
	return
}

func scrapeQueueEdit(ctx context.Context, op string, ids []string) ([]string, error) {
	var result []string
	edit := func(path string) (preferences.Snapshot, error) {
		const key = "scrape_queue"
		p, err := preferences.Load(path, key)
		if err != nil {
			return nil, err
		}
		raw := p.String(key)
		if raw != "" {
			var doc struct{ Items []contract.ScrapeQueueItem }
			if json.Unmarshal([]byte(raw), &doc) != nil || doc.Items == nil {
				return nil, errors.New("刮削队列损坏，已保留原文件")
			}
		}
		b, _ := json.Marshal(map[string]any{"action": "workflow", "stage": "records", "cmd": "queue", "operation": op, "keys": ids, "raw": raw, "at": time.Now().UTC().Format(time.RFC3339Nano)})
		var v contract.QueueChange
		if json.Unmarshal(meta.Dispatch(b), &v) != nil || v.Items == nil {
			return nil, changedScrape
		}
		result = make([]string, 0, len(v.Items))
		for _, i := range v.Items {
			result = append(result, i.SongId)
		}
		if v.Save == nil {
			return nil, nil
		}
		data, err := json.Marshal(v.Save)
		return preferences.Snapshot{key: string(data)}, err
	}
	var err error
	if op == "list" {
		_, err = edit(filepath.Join(appDataDirectory(), "muses_settings.preferences_pb"))
	} else {
		err = patchDesktopSettings(ctx, edit)
	}
	return result, err
}

func (s *scrapeService) handle(ctx context.Context, path string, body, out any) error {
	var a scrapeRequest
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, &a); err != nil {
		return err
	}
	s.Lock()
	defer s.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.root != appDataDirectory() {
		if s.stop != nil {
			return changedScrape
		}
		s.cancelReviewSearch()
		s.root = appDataDirectory()
		s.batch = scrapeSnapshot{Stage: "queue"}
		s.matches = map[string]*desktopMatch{}
		s.review = nil
		s.preview = nil
	}
	if path == singleReviewPath {
		return s.single(ctx, a, out)
	}
	if s.stop != nil && (a.Action == "undo" || a.Action == "restoreHistory") {
		return changedScrape
	}
	if strings.HasPrefix(a.Action, "history") || a.Action == "restoreHistory" || a.Action == "undo" {
		return s.history(ctx, a, out)
	}
	batch := &s.batch
	if a.Revision != 0 && a.Revision != batch.Revision {
		return changedScrape
	}
	if path == "/library/enqueue-untagged" {
		var ids []string
		err = withLibrary(ctx, false, func(tx *sql.Tx) error {
			rows, e := tx.QueryContext(ctx, "SELECT "+songRowColumns+" FROM songs WHERE missing=0 AND sourceType!='ONLINE'")
			if e != nil {
				return e
			}
			defer rows.Close()
			for rows.Next() {
				r, e := scanSongRow(rows.Scan)
				if e != nil {
					return e
				}
				if needsScrape(r, false) {
					ids = append(ids, r.ID)
				}
			}
			return rows.Err()
		})
		if err != nil {
			return err
		}
		batch.QueueIDs, err = scrapeQueueEdit(ctx, "add", ids)
		return err
	}
	if s.stop != nil {
		if a.Action == "stop" || a.Action == "stopWriteback" {
			s.stop()
		} else if a.Action != "" && a.Action != "refreshQueue" {
			return errors.New("刮削任务正在执行")
		}
		return desktopReply(out, batch)
	}
	switch a.Action {
	case "", "refreshQueue", "queue", "clear", "remove", "enqueue":
		op := "list"
		if a.Action == "enqueue" {
			if _, err = scrapeSong(ctx, a.ID); err != nil {
				return err
			}
			op = "add"
		} else if a.Action == "clear" || a.Action == "remove" {
			op = a.Action
		}
		if batch.Stage == "queue" || a.Action != "" {
			ids, e := scrapeQueueEdit(ctx, op, []string{a.ID})
			if e != nil {
				return e
			}
			*batch = scrapeSnapshot{QueueIDs: ids, Stage: "queue", Revision: batch.Revision + 1}
		}
	case "dismissError":
		batch.Error = ""
	case "start", "retry", "retryThrottled":
		ids, e := scrapeQueueEdit(ctx, "list", nil)
		if e != nil {
			return e
		}
		if a.Action == "retry" {
			ids = []string{a.ID}
		} else if a.Action == "retryThrottled" {
			ids = nil
			for _, v := range batch.NetworkFailed {
				ids = append(ids, v.ID)
			}
		}
		if len(ids) == 0 {
			return errors.New("没有待匹配歌曲")
		}
		*batch = scrapeSnapshot{Stage: "matching", Revision: batch.Revision + 1, Total: len(ids)}
		s.matches = map[string]*desktopMatch{}
		job, cancel := context.WithCancel(context.Background())
		s.stop = cancel
		go s.matchBatch(job, ids, s.lookup)
	case "setAllChecked", "selectFields", "setAllFields", "toggleChecked", "toggleField":
		for i := range batch.Candidates {
			c := &batch.Candidates[i]
			if a.ID != "" && c.ID != a.ID {
				continue
			}
			empty := len(c.CheckedFields) == 0
			for _, f := range c.Fields {
				checked := a.Checked
				switch a.Action {
				case "toggleField", "setAllFields":
					if f != a.Field {
						continue
					}
					if a.Action == "toggleField" {
						checked = !slices.Contains(c.CheckedFields, f)
					}
				case "toggleChecked":
					checked = empty
				case "selectFields":
					checked = slices.Contains(a.Selected, f)
				}
				c.CheckedFields = setField(c.CheckedFields, f, checked)
			}
		}
		batch.Revision++
	case "startReviewQueue":
		batch.ReviewQueue = nil
		for _, c := range batch.Candidates {
			batch.ReviewQueue = append(batch.ReviewQueue, c.ID)
		}
		for _, v := range batch.Unmatched {
			batch.ReviewQueue = append(batch.ReviewQueue, v.ID)
		}
		if len(batch.ReviewQueue) > 0 {
			batch.ReviewFirstID = batch.ReviewQueue[0]
		}
	case "cancelReviewQueue", "advanceReview":
		batch.ReviewFirstID = ""
		if a.Action == "advanceReview" {
			batch.ReviewQueue = slices.DeleteFunc(batch.ReviewQueue, func(id string) bool { return id == a.ID })
			if len(batch.ReviewQueue) > 0 {
				batch.ReviewFirstID = batch.ReviewQueue[0]
			}
		}
	case "reviewWritebackFailure":
		batch.ReviewFirstID = a.ID
	case "apply":
		if err := s.validateScrapeSelection(ctx, a.Fields); err != nil {
			return err
		}
		batch.Stage = "writing"
		batch.Current = 0
		batch.Total = len(a.Fields)
		batch.Results = nil
		job, cancel := context.WithCancel(context.Background())
		s.stop = cancel
		go s.writeBatch(job, a.Fields)
	default:
		return errors.New("未知刮削操作")
	}
	return desktopReply(out, batch)
}

func (s *scrapeService) validateScrapeSelection(ctx context.Context, fields map[string][]string) error {
	candidates := s.batch.Candidates
	if s.batch.Stage != "preview" || len(fields) == 0 || len(fields) > len(candidates) {
		return changedScrape
	}
	// 每个编号只核销一次，保留原始选择供后台写入。
	pending := maps.Clone(fields)
	for i := range candidates {
		c := &candidates[i]
		if selected, ok := pending[c.ID]; ok && slices.Equal(selected, c.CheckedFields) && s.matches[c.ID] != nil {
			delete(pending, c.ID)
			if len(pending) == 0 {
				return ctx.Err()
			}
		}
	}
	return changedScrape
}

func setField(fields []string, f string, checked bool) []string {
	if checked && !slices.Contains(fields, f) {
		return append(fields, f)
	}
	if !checked {
		return slices.DeleteFunc(fields, func(k string) bool { return k == f })
	}
	return fields
}
func (s *scrapeService) matchBatch(ctx context.Context, ids []string, lookup providerLookup) {
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		row, err := scrapeSong(ctx, id)
		var m *desktopMatch
		if err == nil {
			m = newDesktopMatch(row)
			err = m.search(ctx, lookup)
		}
		s.Lock()
		// 停止时仍在匹配的歌曲留在队列中，不能记为网络失败或已完成。
		if ctx.Err() != nil {
			s.Unlock()
			break
		}
		b := &s.batch
		b.Current++
		b.CurrentItem = row.Title
		if err != nil {
			b.NetworkFailed = append(b.NetworkFailed, scrapeMissingSong{id, row.Title})
		} else if len(m.view.Text) == 0 || fallbackKey(row.Title) != fallbackKey(m.view.ResolvedTitle) || row.Artist.Valid && fallbackKey(row.Artist.String) != fallbackKey(m.view.ResolvedArtist) {
			b.Unmatched = append(b.Unmatched, scrapeMissingSong{id, row.Title})
		} else {
			s.matches[id] = m
			v := &m.view
			c := scrapeCandidate{ID: id, Title: v.Title, Artist: v.Artist, Album: v.Album, CurrentTitle: v.Title, ResolvedTitle: v.ResolvedTitle, ResolvedArtist: v.ResolvedArtist, ResolvedAlbum: v.ResolvedAlbum, HasCurrentLyrics: row.Lyrics.Valid, HasCurrentCover: row.CoverURI.Valid, Fields: v.Available, CheckedFields: slices.Clone(v.Checked), Confidence: "标题一致"}
			if v.SelectedCover >= 0 {
				c.CoverURL = v.Covers[v.SelectedCover].URL
			}
			b.Candidates = append(b.Candidates, c)
		}
		s.Unlock()
	}
	s.Lock()
	defer s.Unlock()
	s.stop()
	s.stop = nil
	s.batch.Stage = "preview"
	s.batch.Revision++
}

func (s *scrapeService) writeBatch(ctx context.Context, fields map[string][]string) {
	journal := time.Now().UTC().Format("20060102T150405.000000000")
	for id, keys := range fields {
		if ctx.Err() != nil {
			break
		}
		m := s.matches[id]
		result := scrapeWriteResult{ID: id, Title: m.row.Title, Status: "success"}
		if err := writeDesktopSong(ctx, journal, m, keys); err != nil {
			result.Status = "file-failed"
			result.Detail = err.Error()
		}
		s.Lock()
		b := &s.batch
		b.Current++
		b.Results = append(b.Results, result)
		if result.Status == "success" {
			b.JournalID = journal
		}
		s.Unlock()
	}
	s.Lock()
	defer s.Unlock()
	s.stop()
	s.stop = nil
	s.batch.Stage = "result"
	s.batch.Revision++
}
