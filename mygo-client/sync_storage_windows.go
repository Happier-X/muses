package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"time"

	meta "muses/mygo-client/internal/metadata"
	"muses/mygo-client/internal/preferences"
)

// 只暂存已受系统保护的旧值，提交或回滚后立即释放。
var credentialEdits = struct {
	sync.Mutex
	pending map[string]any
}{pending: map[string]any{}}

func desktopCredential(ctx context.Context, args map[string]string) error {
	key, token := "credential."+args["id"], args["token"]
	if args["id"] == "" || token == "" {
		return errors.New("凭据操作缺少编号")
	}
	credentialEdits.Lock()
	defer credentialEdits.Unlock()
	slot := key + "\x00" + token
	prior, exists := credentialEdits.pending[slot]
	switch args["action"] {
	case "prepare":
		if exists {
			return errors.New("重复的凭据操作")
		}
		data, err := preferences.Load(filepath.Join(appDataDirectory(), "muses_settings.preferences_pb"), key)
		if err == nil {
			credentialEdits.pending[slot] = data[key]
		}
		return err
	case "commit":
		delete(credentialEdits.pending, slot)
		return nil
	}
	if !exists {
		return errors.New("凭据操作已失效")
	}
	var next any
	switch args["action"] {
	case "rollback":
		next = prior
	case "clear":
	case "save":
		protected, err := protectUserData([]byte(args["password"]))
		if err != nil {
			return err
		}
		next = protected
	default:
		return errors.New("未知凭据操作")
	}
	err := patchDesktopSettings(ctx, func(string) (preferences.Snapshot, error) { return preferences.Snapshot{key: next}, nil })
	if args["action"] == "rollback" && err == nil {
		delete(credentialEdits.pending, slot)
	}
	return err
}

func saveDesktopSync(ctx context.Context, req map[string]any) error {
	return patchDesktopSettings(ctx, func(path string) (preferences.Snapshot, error) {
		patch := preferences.Snapshot{}
		put := func(key string, value any) error {
			b, err := json.Marshal(value)
			if err == nil {
				patch[key] = string(b)
			}
			return err
		}
		switch req["action"] {
		case "select":
			return patch, put("webdav_sync_selection", req["selection"])
		case "save":
			prev, err := readSyncSettings(ctx)
			if err != nil {
				return nil, err
			}
			c, ok := req["config"].(syncConfig)
			if !ok {
				return nil, errors.New("缺少同步配置")
			}
			if _, err = c.root(); err != nil {
				return nil, err
			}
			secret, _ := req["password"].(string)
			if secret != "" {
				protected, err := protectUserData([]byte(secret))
				if err != nil {
					return nil, err
				}
				patch["credential.muses-data-sync"] = protected
			} else if prev.Config.Username != c.Username || prev.Config.URL != c.URL {
				return nil, errors.New("更换账号后请重新输入密码")
			}
			if prev.Config != c {
				patch["webdav_sync_last_success"] = nil
			}
			if !devicePattern.MatchString(prev.DeviceID) {
				id, err := randomLocalSourceID()
				if err != nil {
					return nil, err
				}
				patch["webdav_sync_device_id"] = id
			}
			return patch, put("webdav_sync_config", c)
		case "apply":
			sel, ok := req["selection"].(webdavSyncSelection)
			if !ok {
				return nil, errors.New("缺少同步选项")
			}
			if sel.Preferences {
				current, err := preferences.Load(path, syncPreferenceKeys...)
				if err != nil {
					return nil, err
				}
				before, _ := req["originalPreferences"].(map[string]any)
				changes, _ := req["preferences"].(map[string]any)
				for k, v := range changes {
					if validSyncPreference(k, v) && current[k] == before[k] {
						patch[k] = v
					}
				}
			}
			dir := filepath.Join(appDataDirectory(), "lxscripts")
			data, err := json.Marshal(map[string]any{"cmd": "sync", "directory": dir, "baseline": req["baseline"], "selection": sel, "entries": req["scripts"], "original": req["originalScripts"]})
			if err != nil {
				return nil, err
			}
			var res struct{ Value struct{ Key string } }
			if json.Unmarshal(meta.Scripts(data, dir), &res) != nil || res.Value.Key == "" {
				return nil, errors.New("同步音源脚本失败")
			}
			patch["webdav_sync_last_success"] = time.Now().UnixMilli()
			return patch, put(res.Value.Key, req["snapshot"])
		}
		return nil, errors.New("未知同步操作")
	})
}
