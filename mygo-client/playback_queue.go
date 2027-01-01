package main

import (
	"context"
	"errors"
	"muses/mygo-client/internal/contract"
	"slices"
	"strings"
)

type playbackQueue struct {
	ID     string
	Queue  []string
	Online []savedOnlineSong
}

// 已在选取搜索或历史引用时校验路径。只补齐宿主 Song 缺少的字段，
// 队列保留重复项，同一编号沿用原先 associateBy 的最后一条引用。
type playbackOnlineSong struct {
	*savedOnlineSong
	SourceType  contract.SourceType `json:"sourceType"`
	DurationSec int64               `json:"durationSec,omitempty"`
}

func (q playbackQueue) onlineByID() map[string]playbackOnlineSong {
	songs := make(map[string]playbackOnlineSong, len(q.Online))
	for i := range q.Online {
		s := &q.Online[i]
		if s.ID != "" {
			songs[s.ID] = playbackOnlineSong{s, contract.SourceTypeOnline, s.DurationMS / 1000}
		}
	}
	return songs
}

// 由串行播放请求持有。版本相同才能复用只读切片，新版本的空列表表示真正清空。
type queueSnapshot struct {
	revision int64
	ids      []string
}

// 手动切歌、暂停和拖动进度与轮询一样复用已确认的队列。命令可能被界面重复使用。
func (q *queueSnapshot) requestBody(body any) any {
	if q.revision == 0 {
		return body
	}
	switch body.(type) {
	case nil, struct{}:
		return struct {
			Revision int64 `json:"queueRevision"`
		}{q.revision}
	}
	args := map[string]any{}
	switch values := body.(type) {
	case map[string]any:
		for k, v := range values {
			args[k] = v
		}
	case map[string]string:
		for k, v := range values {
			args[k] = v
		}
	case map[string]bool:
		for k, v := range values {
			args[k] = v
		}
	default:
		return body
	}
	args["queueRevision"] = q.revision
	return args
}

func (q *queueSnapshot) accept(next *state) {
	if next.QueueRevision != 0 && next.QueueRevision == q.revision {
		next.Queue = q.ids
		return
	}
	q.revision, q.ids = next.QueueRevision, next.Queue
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
		// selectTracks 已返回独立快照，可就地过滤无效引用，避免再次复制所有曲目。
		tracks := currentCatalog.selectTracks([]string{args["pageId"]}, nil)
		tracks = slices.DeleteFunc(tracks, func(track savedOnlineSong) bool { return !validTrackReference(track.Path) })
		q := playbackQueue{ID: args["songId"], Queue: make([]string, len(tracks)), Online: tracks}
		found := false
		for i := range tracks {
			q.Queue[i] = tracks[i].ID
			found = found || q.Queue[i] == q.ID
		}
		if !found {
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
	refs := newQueueReferenceSet(online)
	refs.collect(active)
	if refs.missing > 0 {
		entries, err := onlineHistory(ctx, online)
		if err != nil {
			return playbackQueue{}, err
		}
		for _, entry := range entries {
			if refs.missing == 0 {
				break
			}
			if t := entry.OnlineTrack; t != nil && refs.tracks[entry.SongID] == nil {
				refs.add(&savedOnlineSong{
					ID: entry.SongID, Title: entry.Title, CoverURI: strValue(entry.CoverURI),
					SourceID: t.SourceID, Path: t.Path, Artist: strValue(t.Artist),
					Album: strValue(t.Album), DurationMS: t.DurationMs,
				})
			}
		}
	}
	q.Online = refs.ordered(online)
	for _, key := range ids {
		if _, ok := local[key]; ok || refs.tracks[key] != nil {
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

// 只校验队列需要的引用，按来源优先级保留首个有效值。
type queueReferenceSet struct {
	tracks  map[string]*savedOnlineSong
	missing int
}

func newQueueReferenceSet(ids []string) queueReferenceSet {
	tracks := make(map[string]*savedOnlineSong, len(ids))
	for _, id := range ids {
		tracks[id] = nil
	}
	return queueReferenceSet{tracks: tracks, missing: len(tracks)}
}

func (s *queueReferenceSet) add(track *savedOnlineSong) {
	if prev, wanted := s.tracks[track.ID]; wanted && prev == nil && validTrackReference(track.Path) {
		s.tracks[track.ID] = track
		s.missing--
	}
}

func (s *queueReferenceSet) collect(group []savedOnlineSong) {
	for i := range group {
		if s.missing == 0 {
			break
		}
		s.add(&group[i])
	}
}

func (s queueReferenceSet) ordered(ids []string) []savedOnlineSong {
	result := make([]savedOnlineSong, 0, len(ids))
	for _, id := range ids {
		if v := s.tracks[id]; v != nil {
			result = append(result, *v)
		}
	}
	return result
}

func queueReferences(ids []string, groups ...[]savedOnlineSong) []savedOnlineSong {
	refs := newQueueReferenceSet(ids)
	for _, group := range groups {
		refs.collect(group)
	}
	return refs.ordered(ids)
}
