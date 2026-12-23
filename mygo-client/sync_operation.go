package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"
)

type syncStorageCall func(context.Context, map[string]any, any) error

func syncStorage(ctx context.Context, body map[string]any, out any) error {
	return call(ctx, "/settings/sync-storage", body, out)
}

type syncCapture struct {
	Baseline    *syncSnapshot
	Preferences map[string]any
	Scripts     map[string]syncScript
	History     []syncHistory
	Stats       syncStats
}

func (d syncDAV) download(ctx context.Context, device string) ([]syncSnapshot, *syncDocument, error) {
	ids, err := d.list(ctx)
	if err != nil {
		return nil, nil, err
	}
	var remote []syncSnapshot
	var own *syncDocument
	total := 0
	// 即使服务器目录仍在缓存旧列表，也需单独确认本设备的文件。
	listed := false
	for _, id := range ids {
		if id == device {
			listed = true
		}
	}
	if !listed {
		ids = append(ids, device)
	}
	for _, id := range ids {
		doc, err := d.request(ctx, "GET", id, nil, nil)
		if err != nil {
			return nil, nil, err
		}
		if doc == nil {
			if id == device && !listed {
				continue
			}
			return nil, nil, errors.New("远端文件已变化，请重新同步")
		}
		total += len(doc.body)
		if total > 50<<20 {
			return nil, nil, errors.New("远端同步数据总量过大")
		}
		s := syncSnapshot{Version: 1}
		if json.Unmarshal(doc.body, &s) != nil {
			return nil, nil, errors.New("远端同步文件格式异常")
		}
		if err := s.validate(id, time.Now().UnixMilli()); err != nil {
			return nil, nil, err
		}
		remote = append(remote, s)
		if id == device {
			own = doc
		}
	}
	return remote, own, nil
}

// 先下载并验证全部快照。仅在上传内容回读一致后，才更新曲库、个人数据和同步基线。
func runDataSync(ctx context.Context, d syncDAV, device string, sel webdavSyncSelection, store syncStorageCall, status func(string)) error {
	if sel == (webdavSyncSelection{}) {
		return errors.New("请先选择要同步的内容")
	}
	if !devicePattern.MatchString(device) {
		return errors.New("同步设备标识异常")
	}
	now := time.Now().UnixMilli()
	key := syncHash(d.root.String() + "|" + d.user)
	status("正在读取远端数据…")
	remote, old, err := d.download(ctx, device)
	if err != nil {
		return err
	}
	var own, base syncSnapshot
	for _, s := range remote {
		if s.DeviceID == device {
			own = s
		}
	}
	status("正在合并应用数据…")
	var data syncCapture
	if err := store(ctx, map[string]any{"action": "capture", "baseline": key, "selection": sel}, &data); err != nil {
		return err
	}
	if data.Baseline != nil {
		base = *data.Baseline
	}
	if data.Preferences == nil {
		data.Preferences = map[string]any{}
	}
	if data.Scripts == nil {
		data.Scripts = map[string]syncScript{}
	}
	local := syncSnapshot{Version: 1, DeviceID: device, UpdatedAt: now}
	if sel.Preferences {
		local.Preferences = stampFields(data.Preferences, base.Preferences, now, device)
	}
	if sel.Sources {
		local.Scripts = stampFields(data.Scripts, base.Scripts, now, device)
	}
	if sel.History {
		local.History = data.History
	}
	restore := false
	if sel.Stats {
		local.Stats = data.Stats
		if data.Baseline == nil && old != nil && data.Stats.TotalListenMs == 0 && data.Stats.TotalPlayCount == 0 && len(data.Stats.Days) == 0 && len(data.Stats.Songs) == 0 {
			local.Stats = own.Stats
			restore = true
		}
	}
	captured, err := exportSyncLibrary(ctx, &local, base, sel)
	if err != nil {
		return err
	}
	out := mergeSync(local, own, remote, sel)
	if err := out.validate(device, time.Now().UnixMilli()); err != nil {
		return err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	status("正在上传并校验同步数据…")
	if err := d.publish(ctx, device, raw, old); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	status("正在应用同步数据…")
	ids, err := importSyncLibrary(ctx, captured, out, remote, sel)
	if err != nil {
		return err
	}
	patch := map[string]any{"action": "apply", "baseline": key, "selection": sel, "snapshot": out}
	if sel.Preferences {
		values := map[string]any{}
		for k, v := range out.Preferences {
			values[k] = v.Value
		}
		patch["preferences"], patch["originalPreferences"] = values, data.Preferences
	}
	if sel.Sources {
		changes := map[string]syncScript{}
		for id, item := range out.Scripts {
			if !reflect.DeepEqual(data.Scripts[id], item.Value) {
				changes[id] = item.Value
			}
		}
		patch["scripts"], patch["originalScripts"] = changes, data.Scripts
	}
	if sel.History {
		rows := make([]syncHistory, 0, len(out.History))
		for _, h := range out.History {
			h.SongID = mappedSyncID(ids, h.SongID)
			rows = append(rows, h)
		}
		patch["history"] = rows
	}
	if sel.Stats {
		values := map[string]syncStats{}
		for _, s := range remote {
			if s.DeviceID != device {
				values[s.DeviceID] = s.Stats.remap(ids)
			}
		}
		patch["remote"] = values
		if restore {
			patch["restore"] = own.Stats.remap(ids)
		}
	}
	return store(ctx, patch, &struct{}{})
}

var syncJob struct {
	sync.Mutex
	busy     bool
	status   string
	revision uint64
}

func syncProgress(message string) { syncJob.Lock(); syncJob.status = message; syncJob.Unlock() }

type syncSettings struct {
	Config    syncConfig
	Selection json.RawMessage
	LastSync  int64
	DeviceID  string
}

func syncSelection(raw json.RawMessage) (webdavSyncSelection, error) {
	sel := webdavSyncSelection{true, true, true, true}
	var legacy struct{ Scripts *bool }
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &sel); err != nil {
			return sel, err
		}
		if err := json.Unmarshal(raw, &legacy); err != nil {
			return sel, err
		}
		if legacy.Scripts != nil && !*legacy.Scripts {
			sel.Sources = false
		}
	}
	return sel, nil
}

var syncActions sync.Mutex

// 设置页的轮询可以随页面取消，已开始的同步由应用持有，退出页面后继续。
func requestDataSync(ctx context.Context, args map[string]any) (webdavSyncState, error) {
	syncActions.Lock()
	defer syncActions.Unlock()
	var result webdavSyncState
	action := stringArg(args, "action")
	var saved syncSettings
	for {
		syncJob.Lock()
		busy, rev := syncJob.busy, syncJob.revision
		syncJob.Unlock()
		if action != "" && busy {
			return result, errors.New("请等待当前同步操作完成")
		}
		saved = syncSettings{Config: syncConfig{Directory: "MusesSync"}}
		if err := syncStorage(ctx, map[string]any{}, &saved); err != nil {
			return result, err
		}
		syncJob.Lock()
		result.Status, result.Busy = syncJob.status, syncJob.busy
		changed := rev != syncJob.revision
		syncJob.Unlock()
		if !changed {
			break
		}
	}
	sel, err := syncSelection(saved.Selection)
	if err != nil {
		return result, err
	}
	switch action {
	case "":
	case "select":
		enabled, ok := args["enabled"].(bool)
		if !ok {
			return result, errors.New("无效的同步选项")
		}
		switch stringArg(args, "content") {
		case "preferences":
			sel.Preferences = enabled
		case "sources":
			sel.Sources = enabled
		case "history":
			sel.History = enabled
		case "stats":
			sel.Stats = enabled
		default:
			return result, errors.New("未知的同步内容")
		}
		if err := syncStorage(ctx, map[string]any{"action": "select", "selection": sel}, &saved); err != nil {
			return result, err
		}
	case "test", "sync":
		if action == "sync" && sel == (webdavSyncSelection{}) {
			return result, errors.New("请先选择要同步的内容")
		}
		c := syncConfig{strings.TrimSpace(stringArg(args, "url")), strings.TrimSpace(stringArg(args, "username")), strings.TrimSpace(stringArg(args, "directory"))}
		root, err := c.root()
		if err != nil {
			return result, err
		}
		password := stringArg(args, "password")
		if password == "" && (saved.Config.Username != c.Username || saved.Config.URL != c.URL) {
			return result, errors.New("更换地址或账号后，请重新填写密码")
		}
		if err := syncStorage(ctx, map[string]any{"action": "save", "config": c, "password": password}, &saved); err != nil || saved.Config != c {
			return result, errors.New("配置保存失败，请检查地址、账号、密码和目录")
		}
		secret, err := syncSecret(ctx)
		if err != nil || len(secret) == 0 {
			return result, errors.New("未能读取已保存的同步凭据")
		}
		result.Busy, result.Status = true, "正在准备…"
		syncJob.Lock()
		syncJob.busy, syncJob.status = true, result.Status
		syncJob.Unlock()
		go func() {
			defer clear(secret)
			request, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
			defer cancel()
			dav := syncDAV{root, c.Username, secret}
			var err error
			message := "同步完成，新增音源请扫描并填写密码"
			if action == "test" {
				_, err = dav.list(request)
				message = "连接成功，写入权限将在同步时验证"
			} else {
				err = runDataSync(request, dav, saved.DeviceID, sel, syncStorage, syncProgress)
			}
			if err != nil {
				message = fmt.Sprintf("同步失败，请检查连接或配置。%v", err)
			}
			syncJob.Lock()
			syncJob.status, syncJob.busy = message, false
			syncJob.revision++
			syncJob.Unlock()
		}()
	default:
		return result, errors.New("未知的同步操作")
	}
	result.Config, result.Selection, result.LastSync = saved.Config, sel, saved.LastSync
	return result, nil
}
