package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"muses/mygo-client/internal/contract"
	meta "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/preferences"
)

func desktopReferences(ctx context.Context, ids []string, restore []savedOnlineSong) ([]savedOnlineSong, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req, err := json.Marshal(map[string]any{"action": "workflow", "stage": "onlineSession", "cmd": "exchange", "songIds": ids, "restore": restore})
	if err != nil {
		return nil, err
	}
	var active struct{ Songs []savedOnlineSong }
	if err = json.Unmarshal(meta.Dispatch(req), &active); err != nil {
		return nil, err
	}
	refs := newQueueReferenceSet(ids)
	refs.collect(active.Songs)
	refs.collect(restoredTracks.lookup(ids))
	refs.collect(currentCatalog.selectTracks(nil, ids))
	if refs.missing > 0 {
		records, err := readFavoriteRecords(ctx)
		if err != nil {
			return nil, err
		}
		for _, r := range slices.Backward(records) {
			v := r.Track
			refs.add(&savedOnlineSong{ID: v.ID, SourceID: v.SourceID, Path: v.Reference, Title: v.Title, Artist: v.Artist, Album: v.Album, DurationMS: v.DurationMs, CoverURI: v.CoverURI})
		}
	}
	if refs.missing > 0 {
		history, err := onlineHistory(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, row := range history {
			v := row.OnlineTrack
			if v == nil {
				continue
			}
			s := savedOnlineSong{ID: row.SongID, Title: row.Title, SourceID: v.SourceID, Path: v.Path, DurationMS: v.DurationMs}
			if v.Artist != nil {
				s.Artist = *v.Artist
			}
			if v.Album != nil {
				s.Album = *v.Album
			}
			if row.CoverURI != nil {
				s.CoverURI = *row.CoverURI
			}
			refs.add(&s)
		}
	}
	return refs.ordered(ids), nil
}

func desktopTracks(ctx context.Context, path string, body, out any) error {
	var args struct {
		SongID, Revision string
		Liked            *bool
		Replace          []int
		Restore          []savedOnlineSong
		SongIDs          []string
	}
	if err := desktopReply(&args, body); err != nil {
		return err
	}
	if path == "/player/online-tracks" {
		tracks, err := desktopReferences(ctx, args.SongIDs, args.Restore)
		if err != nil {
			return err
		}
		return desktopReply(out, map[string]any{"songs": tracks})
	}
	tracks, err := desktopReferences(ctx, []string{args.SongID}, nil)
	if err != nil {
		return err
	}
	if len(tracks) != 1 {
		return errors.New("在线曲目引用已失效，请重新搜索")
	}
	t := tracks[0]
	if path == "/library/queue-track" {
		return desktopReply(out, t.track())
	}
	// 版本同时绑定曲目与收藏内容，防止并发编辑覆盖新的收藏。
	revision := func(raw string) string {
		data, _ := json.Marshal(t)
		return fmt.Sprintf("%x", sha256.Sum256(append(data, raw...)))
	}
	const key = "favorite_songs_v1"
	if args.Liked == nil {
		config, err := platformUpdateConfig(ctx)
		if err != nil {
			return err
		}
		p, err := preferences.Load(config.LegacySettings, key)
		if err != nil {
			return err
		}
		var records []favoriteRecord
		if raw := p.String(key); raw != "" && json.Unmarshal([]byte(raw), &records) != nil {
			return errors.New("收藏文件损坏")
		}
		return desktopReply(out, favoriteSnapshot{Revision: revision(p.String(key)), Targets: []song{t.track()}, Saved: savedSelections(records)})
	}
	committed := false
	err = patchDesktopSettings(ctx, func(file string) (preferences.Snapshot, error) {
		p, err := preferences.Load(file, key)
		if err != nil {
			return nil, err
		}
		raw := p.String(key)
		if args.Revision != revision(raw) {
			return nil, nil
		}
		var old []json.RawMessage
		if raw != "" && json.Unmarshal([]byte(raw), &old) != nil {
			return nil, errors.New("收藏文件损坏")
		}
		for i := len(args.Replace) - 1; i >= 0; i-- {
			pos := args.Replace[i]
			if pos < 0 || pos >= len(old) {
				return nil, errors.New("收藏位置失效")
			}
			old = slices.Delete(old, pos, pos+1)
		}
		track := contract.DownloadTrack{Id: t.ID, SourceId: t.SourceID, Reference: t.Path, Title: t.Title, Artist: &t.Artist, Album: &t.Album, DurationMs: t.DurationMS, CoverUri: &t.CoverURI}
		next, err := json.Marshal(contract.FavoriteSelection{Track: track, Liked: *args.Liked})
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(append(old, next))
		committed = true
		return preferences.Snapshot{key: string(data)}, err
	})
	if err != nil {
		return err
	}
	return desktopReply(out, contract.FavoriteCommit{Committed: committed})
}
