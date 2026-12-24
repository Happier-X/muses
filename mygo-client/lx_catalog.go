package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 只解析首个块注释，忽略脚本正文的同名字符串。重复字段沿用首个非空值。
func parseLxMetadata(source string) lxScript {
	_, block, found := strings.Cut(source, "/*")
	if !found {
		return lxScript{}
	}
	block, _, found = strings.Cut(block, "*/")
	if !found {
		return lxScript{}
	}
	block = strings.TrimPrefix(block, "!")
	var result lxScript
	for _, raw := range strings.Split(strings.ReplaceAll(block, "\r", "\n"), "\n") {
		line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "*"))
		index := strings.IndexAny(line, " \t")
		if index < 1 {
			continue
		}
		var dst *string
		switch strings.ToLower(line[:index]) {
		case "@name":
			dst = &result.Name
		case "@author":
			dst = &result.Author
		case "@version":
			dst = &result.Version
		case "@description":
			dst = &result.Description
		default:
			continue
		}
		if *dst == "" {
			*dst = strings.TrimSpace(line[index:])
		}
	}
	return result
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

func loadLxFiles(ctx context.Context, dir string, names map[string]string, loaded []lxScript) ([]lxScript, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	runtime := make(map[string]lxScript, len(loaded))
	for _, item := range loaded {
		runtime[item.ID] = item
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
		item := parseLxMetadata(string(data))
		item.ID = id
		if name := names[id]; name != "" {
			item.Name = name
		}
		if item.Name == "" {
			item.Name = id
		}
		item.Enabled = !lxMarker(filepath.Join(dir, id+".disabled"))
		if item.Enabled {
			item.Platforms = runtime[id].Platforms
			item.QualityKeys = runtime[id].QualityKeys
			item.LoadError = runtime[id].LoadError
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

func loadLxScripts(ctx context.Context) ([]lxScript, error) {
	live, err := lxRuntime(ctx, false)
	if err != nil {
		return nil, err
	}
	dir, err := lxDirectory(ctx)
	if err != nil {
		return nil, err
	}
	names, err := lxSourceNames(ctx)
	if err != nil {
		return nil, err
	}
	return loadLxFiles(ctx, dir, names, live)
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
