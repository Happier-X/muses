package main

import (
	"context"
	"database/sql"
	"errors"
	metasearch "muses/mygo-client/internal/metadata"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 只解析首个块注释，忽略脚本正文的同名字符串。重复字段沿用首个非空值。
func parseLxMetadata(source string) lxScript {
	tags := metasearch.LXMeta(source)
	return lxScript{Name: tags["name"], Version: tags["version"], Author: tags["author"], Description: tags["description"]}
}

func lxDirectory(ctx context.Context) (string, error) {
	cfg, err := platformUpdateConfig(ctx)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(cfg.LegacySettings), "lxscripts"), nil
}

func lxSourceNames(ctx context.Context) (map[string]string, error) {
	names := make(map[string]string)
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT id,name FROM sources WHERE type='ONLINE'")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err != nil {
				return err
			}
			names[id] = name
		}
		return rows.Err()
	})
	return names, err
}

func lxMarker(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

type lxDescribeFunc func(*lxScript, string) error

func loadLxFiles(ctx context.Context, dir string, names map[string]string, describe lxDescribeFunc) ([]lxScript, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var scripts []lxScript
	modified := make(map[string]time.Time)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !strings.HasSuffix(entry.Name(), ".js") || !entry.Type().IsRegular() {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".js")
		if id == "" || lxMarker(filepath.Join(dir, id+".bundled")) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		source := string(data)
		item := parseLxMetadata(source)
		item.ID = id
		if name := names[id]; name != "" {
			item.Name = name
		}
		if item.Name == "" {
			item.Name = id
		}
		item.Enabled = !lxMarker(filepath.Join(dir, id+".disabled"))
		if item.Enabled && describe != nil {
			if err := describe(&item, source); err != nil {
				return nil, err
			}
		}
		scripts = append(scripts, item)
		modified[id] = info.ModTime()
	}
	sort.SliceStable(scripts, func(i, j int) bool { return modified[scripts[i].ID].Before(modified[scripts[j].ID]) })
	return scripts, nil
}

func lxRuntime(ctx context.Context, includeBuiltins bool) ([]lxScript, error) {
	var live struct{ Scripts []lxScript }
	if err := call(ctx, "/sources/lx-runtime", map[string]bool{"includeBuiltins": includeBuiltins}, &live); err != nil {
		return nil, err
	}
	return live.Scripts, nil
}

// 普通音源列表只需要本地名称，不能因脚本引擎不可用而丢失管理入口。
func loadLxCatalog(ctx context.Context, describe lxDescribeFunc) ([]lxScript, error) {
	dir, err := lxDirectory(ctx)
	if err != nil {
		return nil, err
	}
	names, err := lxSourceNames(ctx)
	if err != nil {
		return nil, err
	}
	return loadLxFiles(ctx, dir, names, describe)
}

func loadLxScripts(ctx context.Context) ([]lxScript, error) {
	return loadLxCatalog(ctx, lxDescriber(ctx, lxRuntime))
}

// 一次刷新内共用一次宿主查询，包括失败结果。下次刷新可重新连接。
func lxDescriber(ctx context.Context, fetch func(context.Context, bool) ([]lxScript, error)) lxDescribeFunc {
	var live map[string]lxScript
	var hostErr error
	return func(item *lxScript, source string) error {
		info, err := inspectInstalledLxScript(ctx, source)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			item.LoadError = message(err)
			if errors.Is(err, context.DeadlineExceeded) {
				item.LoadError = "脚本初始化超时"
			}
			return nil
		}
		if info != nil {
			item.Platforms, item.QualityKeys = info.Platforms, info.QualityKeys
			return nil
		}
		if live == nil {
			request, cancel := context.WithTimeout(ctx, 8*time.Second)
			rows, err := fetch(request, false)
			cancel()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			hostErr = err
			live = make(map[string]lxScript, len(rows))
			for _, r := range rows {
				live[r.ID] = r
			}
		}
		if hostErr != nil {
			item.LoadError = "脚本引擎连接失败，请刷新重试"
			return nil
		}
		row, ok := live[item.ID]
		if !ok {
			item.LoadError = "脚本未加载，请刷新重试"
			return nil
		}
		item.Platforms, item.QualityKeys, item.LoadError = row.Platforms, row.QualityKeys, row.LoadError
		return nil
	}
}

func readLxEditDetails(ctx context.Context, id string) (lxEditDetails, error) {
	var details lxEditDetails
	if id == "" || !filepath.IsLocal(id) || strings.ContainsAny(id, "/\\:") {
		return details, errors.New("无效的脚本编号")
	}
	dir, err := lxDirectory(ctx)
	if err != nil {
		return details, err
	}
	names, err := lxSourceNames(ctx)
	if err != nil {
		return details, err
	}
	entries, err := loadLxFiles(ctx, dir, names, nil)
	if err != nil {
		return details, err
	}
	for _, item := range entries {
		if item.ID != id {
			continue
		}
		details.Name = item.Name
		address, err := os.ReadFile(filepath.Join(dir, id+".url"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return details, err
		}
		details.URL = string(address)
		return details, nil
	}
	return details, errors.New("找不到自定义在线音源")
}

func lxQualityOptions(scripts []lxScript, preferred string) searchQualityOptions {
	available := make(map[string]bool)
	for _, script := range scripts {
		if script.LoadError != "" {
			continue
		}
		for _, key := range script.QualityKeys {
			available[key] = true
		}
	}
	result := searchQualityOptions{Quality: preferred}
	for _, key := range playbackQualityKeys {
		if available[key] {
			result.Qualities = append(result.Qualities, searchQualityOption{Key: key, Label: downloadQualityLabel(key), HighTier: key != "128k" && key != "192k" && key != "320k"})
		}
	}
	return result
}

func readLxQualityOptions(ctx context.Context) (searchQualityOptions, error) {
	live, err := lxRuntime(ctx, true)
	if err != nil {
		return searchQualityOptions{}, err
	}
	var prefs playbackSettings
	if err = readPlaybackSettings(ctx, &prefs); err != nil {
		return searchQualityOptions{}, err
	}
	return lxQualityOptions(live, prefs.Quality), nil
}
