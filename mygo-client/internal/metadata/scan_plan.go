package metadata

import (
	"regexp"
	"slices"
	"strings"
)

var scanOutput = regexp.MustCompile("^muses-scan-[0-9]+$")

func scanPlan(m object) any {
	switch m["cmd"] {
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
