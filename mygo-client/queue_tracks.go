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
		var missing []string
		for id := range wanted {
			if _, ok := kept[id]; !ok {
				missing = append(missing, id)
			}
		}
		if retained := len(wanted) - len(missing); retained < len(kept) {
			next := make(map[string]song, retained)
			for id, track := range kept {
				if wanted[id] {
					next[id] = track
				}
			}
			kept = next
			cached.Set(kept)
		}
		if len(missing) == 0 {
			return
		}
		// 集合变化或关闭面板时，MyGo 会取消本次读取并丢弃迟到的结果。
		result := ui.NewAsync(func() bool { return true }, func(ctx context.Context, _ bool) (map[string]song, error) {
			ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			found, err := load(ctx, missing)
			if err != nil || len(found) == 0 {
				return nil, nil
			}
			// 保持已发布的快照只读，在后台合并后一次交给界面。
			next := make(map[string]song, len(kept)+len(found))
			maps.Copy(next, kept)
			for _, id := range missing {
				if track, ok := found[id]; ok {
					next[id] = track
				}
			}
			return next, nil
		})
		ui.WatchFunc(result.Get, func(next, _ map[string]song) {
			if next != nil {
				cached.Set(next)
			}
		}, nil)
	}, maps.Equal[map[string]bool, map[string]bool])
	return cached
}
