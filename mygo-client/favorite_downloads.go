package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// 只传曲目与任务标识。下载地址、歌词和本地文件路径均由存储端读取。
type favoriteBatch struct {
	Selected []string          `json:"selected"`
	Queue    []string          `json:"queue"`
	Add      []string          `json:"add"`
	Remove   []string          `json:"remove"`
	Resume   map[string]string `json:"resume"`
}

func planFavoriteDownloads(missing []song, tasks []downloadTask) favoriteBatch {
	plan := favoriteBatch{Queue: []string{}, Add: []string{}, Remove: []string{}, Resume: map[string]string{}}
	byID := map[string][]int{}
	byTitle := map[string][]int{}
	for i, t := range tasks {
		plan.Queue = append(plan.Queue, t.ID)
		byID[t.SongID] = append(byID[t.SongID], i)
		if key := songIdentity(t.Title); key != "" {
			byTitle[key] = append(byTitle[key], i)
		}
	}
	removed := map[string]bool{}
	for _, track := range missing {
		matches := byID[track.ID]
		for _, i := range byTitle[songIdentity(track.Title)] {
			if tasks[i].SongID != track.ID && sameArtists(tasks[i].Artist, track.Artist) {
				matches = append(matches, i)
			}
		}
		// 已在运行或等待调度的任务优先，其次复用未完成任务，保留已有续传信息。
		running := false
		var pending *downloadTask
		for _, i := range matches {
			t := &tasks[i]
			if t.Active {
				running = true
				break
			}
			if t.Status != "COMPLETED" && pending == nil {
				pending = t
			}
		}
		if running {
			continue
		}
		if pending != nil {
			plan.Selected = append(plan.Selected, track.ID)
			plan.Resume[pending.ID] = pending.Status
			continue
		}
		for _, i := range matches {
			id := tasks[i].ID
			if !removed[id] {
				plan.Remove = append(plan.Remove, id)
				removed[id] = true
			}
		}
		plan.Selected = append(plan.Selected, track.ID)
		plan.Add = append(plan.Add, track.ID)
	}
	return plan
}

func startFavoriteDownloads(ctx context.Context) (downloadQueue, error) {
	var result downloadQueue
	for range 3 {
		live, err := readLiveDownloads(ctx)
		if err != nil {
			return result, err
		}
		online, err := onlineFavorites(ctx)
		if err != nil {
			return result, err
		}
		fixed, err := fixedFavorites(ctx)
		if err != nil {
			return result, err
		}
		missing := missingFavorites(fixed, online)
		if len(missing) == 0 {
			result.Message = "喜欢的歌曲都已在曲库中"
			return result, nil
		}
		plan := planFavoriteDownloads(missing, live.Tasks)
		if len(plan.Add)+len(plan.Resume) == 0 {
			result.Message = "喜欢的歌曲正在下载中"
			return result, nil
		}
		payload, err := json.Marshal(plan)
		if err != nil {
			return result, err
		}
		var reply struct{ Started *int }
		if err := call(ctx, downloadsPath, map[string]string{"action": "favoriteBatch", "value": string(payload)}, &reply); err != nil {
			return result, err
		}
		if reply.Started == nil {
			return result, errors.New("下载服务未返回任务数量")
		}
		if *reply.Started < 0 {
			continue
		}
		result.Message = fmt.Sprintf("已开始下载 %d 首喜欢的歌曲", *reply.Started)
		return result, nil
	}
	return result, errors.New("下载队列已变化，请重试")
}
