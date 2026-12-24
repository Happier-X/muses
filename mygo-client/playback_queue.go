package main

import (
	"context"
	"errors"
	"slices"
	"strings"
)

type playbackQueue struct {
	ID     string
	Queue  []string
	Online []savedOnlineSong
}

func activeOnlineTracks(ctx context.Context, ids []string) ([]savedOnlineSong, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var response struct{ Songs []savedOnlineSong }
	err := call(ctx, "/player/online-tracks", map[string][]string{"songIds": ids}, &response)
	return response.Songs, err
}

// 播放使用页面生成时的引用，避免后续搜索覆盖已选的音源或音质。
func resolvePlaybackQueue(ctx context.Context, body any) (playbackQueue, error) {
	if args, ok := body.(map[string]string); ok && args["scope"] == "search" {
		q := playbackQueue{ID: args["songId"]}
		for _, track := range currentCatalog.selectTracks([]string{args["pageId"]}, nil) {
			if validTrackReference(track.Path) {
				q.Queue = append(q.Queue, track.ID)
				q.Online = append(q.Online, track)
			}
		}
		if !slices.Contains(q.Queue, q.ID) {
			return playbackQueue{}, errors.New("曲目列表已失效，请刷新页面")
		}
		return q, nil
	}
	if args, ok := body.(map[string]any); ok && args["scope"] == "history" {
		ids, _ := args["songIds"].([]string)
		id, _ := args["songId"].(string)
		return historyPlaybackQueue(ctx, id, ids)
	}
	id, ids, err := libraryQueue(ctx, body)
	if err == nil && ids == nil {
		err = errors.New("缺少播放队列")
	}
	return playbackQueue{ID: id, Queue: ids}, err
}

func historyPlaybackQueue(ctx context.Context, id string, ids []string) (playbackQueue, error) {
	local, err := loadPlayableSongs(ctx, ids)
	if err != nil {
		return playbackQueue{}, err
	}
	q := playbackQueue{ID: id}
	var missing []string
	for _, key := range ids {
		if _, ok := local[key]; !ok {
			missing = append(missing, key)
		}
	}
	online := onlineQueueIDs(missing)
	active, err := activeOnlineTracks(ctx, online)
	if err != nil {
		return playbackQueue{}, err
	}
	q.Online = queueReferences(online, active)
	if len(q.Online) < len(online) {
		entries, err := onlineHistory(ctx, online)
		if err != nil {
			return playbackQueue{}, err
		}
		var saved []savedOnlineSong
		for _, entry := range entries {
			if t := entry.OnlineTrack; t != nil {
				saved = append(saved, savedOnlineSong{ID: entry.SongID, Title: entry.Title, CoverURI: strValue(entry.CoverURI), SourceID: t.SourceID, Path: t.Path, Artist: strValue(t.Artist), Album: strValue(t.Album), DurationMS: t.DurationMs})
			}
		}
		q.Online = queueReferences(online, active, saved)
	}
	available := map[string]bool{}
	for _, t := range q.Online {
		available[t.ID] = true
	}
	for _, key := range ids {
		if _, ok := local[key]; ok || available[key] {
			q.Queue = append(q.Queue, key)
		}
	}
	if !slices.Contains(q.Queue, id) {
		return playbackQueue{}, errors.New("歌曲已不在曲库中")
	}
	return q, nil
}

func onlineQueueIDs(queue []string) []string {
	var ids []string
	seen := make(map[string]bool)
	for _, id := range queue {
		if strings.HasPrefix(id, "online:") && !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	return ids
}

func queueReferences(ids []string, groups ...[]savedOnlineSong) []savedOnlineSong {
	found := make(map[string]savedOnlineSong)
	for _, group := range groups {
		for _, v := range group {
			if _, ok := found[v.ID]; !ok && validTrackReference(v.Path) {
				found[v.ID] = v
			}
		}
	}
	result := make([]savedOnlineSong, 0, len(ids))
	for _, id := range ids {
		if v, ok := found[id]; ok {
			result = append(result, v)
		}
	}
	return result
}
