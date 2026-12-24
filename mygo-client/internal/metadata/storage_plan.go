package metadata

import (
	"regexp"
	"strings"
)

var audioSuffix = regexp.MustCompile("^[A-Za-z0-9]{1,8}$")
var downloadTypes = map[string]string{"mp3": "audio/mpeg", "flac": "audio/flac", "m4a": "audio/mp4", "ogg": "audio/ogg", "wav": "audio/wav", "aac": "audio/aac", "json": "application/json", "jpg": "image/jpeg", "png": "image/png", "webp": "image/webp", "gif": "image/gif", "lrc": "application/octet-stream"}

func storageGrant(path, primary string, trees []any, file bool) any {
	best := -1
	var out object
	for i, v := range trees {
		tree := val(v)
		volume, rel, ok := strings.Cut(tree, ":")
		if !ok || volume == "" || volume == "." || volume == ".." || strings.ContainsAny(volume, "/\\") || strings.EqualFold(volume, "raw") {
			continue
		}
		root := "/storage/" + volume
		if strings.EqualFold(volume, "primary") {
			root = strings.TrimRight(primary, "/")
		}
		if root == "" || !strings.HasPrefix(path, root+"/") && path != root {
			continue
		}
		relative := strings.TrimPrefix(strings.TrimPrefix(path, root), "/")
		dir := strings.Trim(rel, "/")
		if relative != dir && !strings.HasPrefix(relative, dir+"/") && dir != "" {
			continue
		}
		if file && relative == dir {
			continue
		}
		safe := true
		for _, name := range strings.Split(relative, "/") {
			if name == "." || name == ".." || name == "" && relative != "" {
				safe = false
			}
		}
		if !safe || len(dir) <= best {
			continue
		}
		best = len(dir)
		rest := strings.TrimPrefix(strings.TrimPrefix(relative, dir), "/")
		parts := []string{}
		if rest != "" {
			parts = strings.Split(rest, "/")
		}
		out = object{"index": i, "document": volume + ":" + relative, "parts": parts}
	}
	return out
}
func storagePlan(m object) any {
	switch m["cmd"] {
	case "folder":
		if val(m, "authority") != "com.android.externalstorage.documents" {
			return nil
		}
		volume, rel, _ := strings.Cut(val(m, "tree"), ":")
		if strings.TrimSpace(volume) == "" || volume == "." || volume == ".." || strings.EqualFold(volume, "raw") || strings.ContainsAny(volume, "/\\") || strings.Contains(rel, "\\") {
			return nil
		}
		for _, part := range strings.Split(rel, "/") {
			if part == "." || part == ".." {
				return nil
			}
		}
		root := "/storage/" + volume
		if strings.EqualFold(volume, "primary") {
			root = strings.TrimRight(val(m, "primary"), "/")
		}
		if root == "" {
			return nil
		}
		if rel != "" {
			return root + "/" + rel
		}
		return root
	case "grant":
		return storageGrant(val(m, "path"), val(m, "primary"), list(m, "trees"), m["file"] == true)
	case "extension":
		name := val(m, "name")
		if i := strings.LastIndexByte(name, '.'); i >= 0 && audioSuffix.MatchString(name[i+1:]) {
			return name[i+1:]
		}
	case "save":
		root := val(m, "directory")
		grant := m["kind"] == "LOCAL"
		if m["kind"] == "DEVICE" {
			root = str(m, "configured")
			grant = root != ""
			if !grant {
				root = val(m, "default")
			}
		}
		types, warnings := []string{}, []string{}
		for _, v := range list(m, "extensions") {
			mime := downloadTypes[strings.ToLower(val(v))]
			if mime == "" {
				mime = "text/plain"
			}
			types = append(types, mime)
			warnings = append(warnings, val(v)+" 附属信息保存失败，音频已保存")
		}
		return object{"root": root, "grant": grant, "types": types, "warnings": warnings, "interval": 250000000, "buffer": 65536}
	case "recovery":
		result := object{"ok": false, "code": "write_failed"}
		detail := val(m, "detail")
		switch {
		case m["started"] != true:
			result["message"] = "本地文件未改动，无法取得写入权限，请在音源设置中重新选择歌曲所在目录后重试：" + detail
		case m["restored"] == true:
			result["message"] = "本地文件保存失败，已恢复原音频：" + detail
		default:
			result["message"] = "本地文件保存失败：" + detail + "；恢复失败，原音频备份已保留在 " + val(m, "backup")
		}
		return result
	}
	return nil
}
