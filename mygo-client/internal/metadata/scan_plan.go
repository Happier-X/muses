package metadata

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var scanOutput = regexp.MustCompile("^muses-scan-[0-9]+$")

func scanPlan(m object) any {
	switch m["cmd"] {
	case "origin":
		source := val(m, "source")
		out := object{"path": source, "kind": "local", "cover": "cover_" + fingerprint(val(m, "song")) + ".jpg"}
		switch {
		case strings.HasPrefix(source, "http://"), strings.HasPrefix(source, "https://"):
			out["kind"] = "remote"
		case strings.HasPrefix(source, "file://"):
			path := strings.TrimPrefix(source, "file://")
			if u, e := url.Parse(source); e == nil && u.Path != "" {
				path = u.Path
			}
			out["path"] = path
		case strings.HasPrefix(source, "content://"):
			out["kind"] = "document"
			if m["display"] != nil {
				display := val(m, "display")
				ext := filepath.Ext(display)
				out["title"] = strings.TrimSuffix(display, ext)
				out["extension"] = strings.TrimPrefix(ext, ".")
			}
			if f, e := os.Stat(val(m, "physical")); e == nil && f.Mode().IsRegular() {
				out["revision"] = fmt.Sprintf("%d:%d", f.ModTime().UnixMilli(), f.Size())
			} else if m["modified"] != nil && m["length"] != nil {
				out["revision"] = val(m, "modified") + ":" + val(m, "length")
			}
		}
		return out
	case "request":
		if m["operation"] != "list" {
			files := list(m, "files")
			if len(files) == 0 {
				return nil
			}
			prefix := strings.TrimRight(val(m, "root"), "/") + "/"
			for _, f := range files {
				if !strings.HasPrefix(val(f), prefix) {
					return nil
				}
			}
		}
		if m["operation"] == "index" {
			return object{"timeout": 60000}
		}
		if !scanOutput.MatchString(val(m, "output")) || m["operation"] != "list" && (m["operation"] != "tags" || m["fresh"] != true) {
			return nil
		}
		return object{"columns": []string{"_id", "_display_name", "_data", "title", "artist", "album", "duration"}, "selection": "is_music != 0"}
	case "rows":
		result := []object{}
		for _, raw := range list(m, "rows") {
			cols, ok := raw.([]any)
			if !ok || len(cols) != 7 {
				continue
			}
			path := strings.ReplaceAll(val(cols[2]), "\\", "/")
			if !strings.HasPrefix(path, val(m, "prefix")) {
				continue
			}
			entry := object{"file": path, "path": val(m, "collection") + "/" + val(cols[0]), "durationMs": max(int64(0), longValue(cols[6]))}
			for i, k := range map[int]string{1: "displayName", 3: "storeTitle", 4: "storeArtist", 5: "storeAlbum"} {
				if cols[i] != nil && (i < 4 || cols[i] != m["unknown"]) {
					entry[k] = cols[i]
				}
			}
			result = append(result, entry)
		}
		return result
	case "merge":
		result := obj(m, "standard")
		if result == nil {
			result = object{}
		}
		for i, k := range list(m, "names") {
			key := val(k)
			if key != "" && result[key] == nil {
				value := at(m, i, "values")
				if str(value) != "" {
					result[key] = value
				}
			}
		}
		return result
	case "fields":
		fields := object{}
		for key, v := range obj(m, "standard") {
			if str(v) != "" {
				fields[strings.ToLower(key)] = v
			}
		}
		names := []string{}
		for _, v := range list(m, "names") {
			key := strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(str(v)))
			if fields[key] != nil || !slices.Contains(list(m, "allowed"), any(key)) {
				key = ""
			}
			names = append(names, key)
		}
		return object{"fields": fields, "names": names}
	}
	return nil
}

// 曲库沿用源和路径生成的标识，播放器直接使用曲目标识。写完才替换旧缓存。
func WriteCover(base, key, data string, scan bool) (string, error) {
	if !filepath.IsAbs(base) || len(data) == 0 {
		return "", errors.New("封面内容或目录无效")
	}
	if scan {
		key = fingerprint(key)
	}
	path := filepath.Join(base, "covers")
	if err := os.MkdirAll(path, 0700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return "", err
	}
	defer root.Close()
	name := fingerprint(key) + ".jpg"
	old, e := root.Lstat(name)
	if e != nil || !old.Mode().IsRegular() || old.Size() != int64(len(data)) {
		if err := atomicText(root, name, data); err != nil {
			return "", err
		}
	}
	u := url.URL{Scheme: "file", Path: filepath.Join(path, name)}
	return u.String(), nil
}
