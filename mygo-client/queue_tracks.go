package main

import (
	"context"
	"maps"
	"time"

	"github.com/egoist/mygo/ui"
)

// 只跟踪队列中曲库未覆盖的歌曲集合。重排和重复入队不打断正在进行的读取。
func queueTrackCache(ids func() []string, libraryIndex func() map[string]*song,
	load func(context.Context, []string) (map[string]song, error)) *ui.Signal[map[string]song] {
	view := ui.Current()
	hidden := view.WindowHidden()
	cached := ui.NewSignalFunc(map[string]song(nil), nil)
	ui.WatchFunc(func() map[string]bool {
		known := libraryIndex()
		wanted := make(map[string]bool)
		for _, id := range ids() {
			if id != "" && known[id] == nil {
				wanted[id] = true
			}
		}
		return wanted
	}, func(wanted, _ map[string]bool) {
		kept := cached.Peek()
		retained := 0
		for id := range kept {
			if wanted[id] {
				retained++
			}
		}
		if retained < len(kept) {
			next := make(map[string]song, retained)
			for id, track := range kept {
				if wanted[id] {
					next[id] = track
				}
			}
			cached.Set(next)
		}
		if retained == len(wanted) {
			return
		}
		ui.Watch(hidden.Get, func(paused, _ bool) {
			if paused {
				return
			}
			// 恢复时只补查还未命中的曲目，保留已展示的结果。
			batch := queueTrackBatch{tracks: cached.Peek()}
			for id := range wanted {
				if _, ok := batch.tracks[id]; !ok {
					batch.missing = append(batch.missing, id)
				}
			}
			if len(batch.missing) > 0 {
				watchQueueTracks(view, cached, batch, load)
			}
		})
	}, maps.Equal[map[string]bool, map[string]bool])
	return cached
}

type queueTrackBatch struct {
	tracks  map[string]song
	missing []string
	attempt int
}

func watchQueueTracks(view *ui.Context, cached *ui.Signal[map[string]song], initial queueTrackBatch,
	load func(context.Context, []string) (map[string]song, error)) {
	request := ui.NewSignal(&initial)
	result := ui.NewAsync(request.Get, func(ctx context.Context, batch *queueTrackBatch) (*queueTrackBatch, error) {
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		// 部分失败时保留命中项，按未命中的 ID 重试。取消或超时的结果不写入缓存。
		found, _ := load(ctx, batch.missing)
		next := &queueTrackBatch{tracks: batch.tracks, attempt: batch.attempt + 1}
		if ctx.Err() != nil || len(found) == 0 {
			next.missing = batch.missing
			return next, nil
		}
		// 后台合并，不修改界面正在使用的快照。
		next.tracks = make(map[string]song, len(batch.tracks)+len(found))
		maps.Copy(next.tracks, batch.tracks)
		for _, id := range batch.missing {
			if track, ok := found[id]; ok {
				next.tracks[id] = track
			} else {
				next.missing = append(next.missing, id)
			}
		}
		return next, nil
	})
	ui.Watch(result.Get, func(next, _ *queueTrackBatch) {
		if len(next.tracks) > len(cached.Peek()) {
			cached.Set(next.tracks)
		}
		// 永久失效的引用不应无限轮询。计时器和请求随队列、窗口可见性和面板生命周期一起释放。
		delays := [...]time.Duration{2 * time.Second, 6 * time.Second}
		if len(next.missing) > 0 && next.attempt <= len(delays) {
			ui.OnCleanup(view.After(delays[next.attempt-1], func() { request.Set(next) }))
		}
	})
}
