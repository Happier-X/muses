package metadata

import (
	"net/url"
	"path"
	"regexp"
	"strings"
)

var davUUID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

func davBase(raw string) string {
	u, e := url.Parse(strings.TrimSpace(raw))
	if e != nil || u.User != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	// 只按同源路径选择凭据，拒绝可能被服务端再次规范化的目录。
	if strings.Contains(u.Path, "\\") {
		return ""
	}
	for _, part := range strings.Split(u.Path, "/") {
		if part == ".." || part == "." {
			return ""
		}
	}
	return u.Scheme + "://" + strings.ToLower(u.Host) + strings.TrimRight(u.Path, "/")
}
func dav(m object) any {
	switch m["cmd"] {
	case "target":
		return davTarget(m)
	case "sameServer":
		server := davBase(val(m, "server"))
		target := davBase(val(m, "url"))
		return server != "" && (target == server || strings.HasPrefix(target, server+"/"))
	case "complete":
		song, edits := obj(m, "song"), obj(m, "changes")
		meta := obj(song, "metaSources")
		if meta == nil {
			meta = object{}
		}
		for _, key := range []string{"title", "artist", "album", "coverUri", "lyrics"} {
			if edits[key] == nil {
				continue
			}
			song[key] = edits[key]
			switch key {
			case "coverUri":
				if edits[key] == "" {
					song[key] = nil
				}
				meta["cover"] = "EMBEDDED"
			case "lyrics":
				song["lyricsSource"] = "EMBEDDED"
				song["lyricsFormat"] = edits["lyricsFormat"]
				enumWire(song, "lyricsFormat", false, "lrc", "ttml", "qrc", "yrc")
			default:
				meta[key] = "EMBEDDED"
			}
		}
		song["metaSources"] = meta
		return song
	case "base":
		return davBase(val(m, "url"))
	case "account":
		target := davBase(val(m, "url"))
		if target == "" {
			return nil
		}
		size, index := 0, -1
		for i, raw := range list(m, "servers") {
			base := davBase(val(raw))
			if len(base) > size && (target == base || strings.HasPrefix(target, base+"/")) {
				size, index = len(base), i
			}
		}
		if index >= 0 {
			return index
		}
	case "authorize":
		id := val(m, "id")
		switch m["operation"] {
		case "prepare":
			return m["type"] == "WEBDAV" || m["type"] == nil && davUUID.MatchString(id) && m["hasOld"] != true
		case "save":
			return m["valid"] == true && m["password"] == true
		case "clear":
			return m["valid"] == true && m["existing"] == true
		case "commit", "rollback":
			return m["valid"] == true
		}
		return false
	case "prepare":
		ext := val(m, "extension")
		if ext != path.Base(ext) || strings.ContainsAny(ext, "/\\\x00") || ext == ".." || ext == "." {
			return nil
		}
		return fileBase("", val(m, "title")) + "." + ext
	case "upload":
		switch {
		case m["hash"] == m["prepared"]:
			return "done"
		case m["verify"] == true:
			return "尚未确认网盘保存完整，本地文件已保留，请稍后补传"
		case m["hash"] != m["original"]:
			return "远端文件已经变化，已停止补传，请重新核对；本地文件仍已保留"
		case m["tag"] == nil:
			return "服务器未提供可靠的文件版本，已保留本地文件，请导出后自行上传"
		default:
			return "write"
		}
	case "journal":
		total := 0
		seen := map[string]bool{}
		indices := []int{}
		for i, row := range list(m, "journals") {
			id := val(row, "id")
			if seen[id] || get(row, "empty") == true {
				continue
			}
			seen[id] = true
			total += integer(get(row, "size"))
			if total > 8<<20 || len(indices) >= 20 {
				break
			}
			indices = append(indices, i)
		}
		return indices

	}
	return nil
}

func davTarget(m object) any {
	base, raw := str(m, "server"), val(m, "path")
	server, e := url.Parse(base)
	if e != nil || davBase(base) == "" || server.RawQuery != "" || server.Fragment != "" {
		return nil
	}
	server.RawPath = ""
	if m["directory"] == true {
		for _, part := range strings.Split(raw, "/") {
			if part == "." || part == ".." || strings.Contains(part, "\\") {
				return nil
			}
			if strings.TrimSpace(part) != "" {
				server.Path = strings.TrimRight(server.Path, "/") + "/" + part
			}
		}
		server.Path = strings.TrimRight(server.Path, "/") + "/"
		return server.String()
	}
	target := server
	if u, err := url.Parse(raw); err == nil && u.IsAbs() {
		if u.User != nil || u.Scheme != server.Scheme || !strings.EqualFold(u.Host, server.Host) {
			return nil
		}
		target = u
	} else {
		if strings.Contains(raw, "://") {
			return nil
		}
		target.Path = strings.TrimRight(server.Path, "/") + NormalizeWebDavPath(raw)
	}
	if dav(object{"cmd": "sameServer", "server": base, "url": target.String()}) != true {
		return nil
	}
	ext := strings.TrimPrefix(path.Ext(target.Path), ".")
	if len(ext) > 5 || !extensionPattern.MatchString(strings.ToLower(ext)) {
		ext = "tmp"
	}
	return object{"url": target.String(), "extension": "." + ext}
}
