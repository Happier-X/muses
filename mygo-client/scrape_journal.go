package main

import (
	"context"
	"encoding/json"
	"fmt"
	"muses/mygo-client/internal/preferences"
	"slices"
)

type historySong struct{ ID, Title, Artist string }
type historyBatch struct {
	ID, Date string
	Songs    []historySong
}

func readScrapeBatches(ctx context.Context) ([]historyBatch, error) {
	cfg, err := platformUpdateConfig(ctx)
	if err != nil {
		return nil, err
	}
	p, err := preferences.Load(cfg.LegacySettings, "scrape_rollback_journal", "scrape_rollback_history")
	if err != nil {
		return nil, err
	}
	return rollbackBatches(p.String("scrape_rollback_journal"), p.String("scrape_rollback_history")), nil
}

// 当前批次优先。旧版本没有 fileSaved 字段，按已确认保存处理。
func rollbackBatches(current, archive string) []historyBatch {
	var saved []string
	if json.Unmarshal([]byte(archive), &saved) != nil {
		saved = nil
	}
	seen := map[string]bool{}
	var batches []historyBatch
	for _, raw := range append([]string{current}, saved...) {
		var journal struct {
			JournalID string
			Entries   []json.RawMessage
		}
		if json.Unmarshal([]byte(raw), &journal) != nil || journal.Entries == nil || seen[journal.JournalID] {
			continue
		}
		seen[journal.JournalID] = true
		batch := historyBatch{ID: journal.JournalID}
		for _, data := range journal.Entries {
			var entry struct {
				SongID        *string
				CreatedAt     string
				FileSaved     json.RawMessage
				ChangedFields json.RawMessage
				SongBefore    struct {
					Title  *string
					Artist string
				}
			}
			if json.Unmarshal(data, &entry) != nil || entry.SongID == nil || entry.SongBefore.Title == nil {
				continue
			}
			if flag := string(entry.FileSaved); flag != "" && flag != "true" && flag != "\"true\"" {
				continue
			}
			if len(entry.ChangedFields) > 0 && entry.ChangedFields[0] != '[' {
				continue
			}
			if len(batch.Songs) == 0 {
				batch.Date = entry.CreatedAt
			}
			batch.Songs = append(batch.Songs, historySong{*entry.SongID, *entry.SongBefore.Title, entry.SongBefore.Artist})
		}
		if len(batch.Songs) > 0 {
			batches = append(batches, batch)
		}
		if len(batches) == 20 {
			break
		}
	}
	return batches
}

type historyChange struct{ Label, Current, Historical string }
type historyValues struct {
	Title, Artist, Album string
	LyricsLength         int
}

func (p *scrapeHistoryPreview) UnmarshalJSON(data []byte) error {
	type fields scrapeHistoryPreview
	var wire struct {
		fields
		ChangedFields   []string
		Before, Current historyValues
		CoverWritten    bool
		CoverSize       *int
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*p = scrapeHistoryPreview(wire.fields)
	if wire.ChangedFields == nil {
		return nil
	}
	add := func(key, label, from, to string) {
		if slices.Contains(wire.ChangedFields, key) {
			p.Changes = append(p.Changes, historyChange{label, from, to})
		}
	}
	a, b := wire.Current, wire.Before
	add("title", "标题", a.Title, b.Title)
	add("artist", "歌手", a.Artist, b.Artist)
	add("album", "专辑", a.Album, b.Album)
	add("lyrics", "歌词", fmt.Sprintf("当前 %d 字", a.LyricsLength), fmt.Sprintf("历史 %d 字", b.LyricsLength))
	if slices.Contains(wire.ChangedFields, "cover") {
		switch {
		case !wire.CoverWritten:
			p.CoverDescription = "封面：仅恢复曲库展示地址"
		case wire.CoverSize == nil:
			p.CoverDescription = "封面：没有可靠的主封面快照，无法恢复本次全部字段"
		case *wire.CoverSize == 0:
			p.CoverDescription = "封面：恢复为无内嵌封面"
		default:
			p.CoverDescription = "封面：恢复保存的主封面字节（不含其他图片帧）"
			p.HasHistoricalCover = true
		}
	}
	return nil
}
