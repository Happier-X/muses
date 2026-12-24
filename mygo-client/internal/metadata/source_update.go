package metadata

import (
	"encoding/json"
	"fmt"
	"unicode/utf16"
)

func sourceUpdate(m object) any {
	switch m["cmd"] {
	case "begin":
		previous := obj(m, "previous")
		success := previous["success"]
		if success == nil {
			success = 0
		}
		return object{"wait": builtin(object{"cmd": "wait", "success": success, "attempt": previous["attempt"], "now": m["now"]}), "success": success, "status": "正在检查内置音源更新…"}
	case "directory", "scripts":
		var items []any
		if json.Unmarshal([]byte(val(m, "raw")), &items) != nil {
			return nil
		}
		if m["cmd"] == "directory" {
			return builtin(object{"cmd": "latest", "items": items})
		}
		return builtin(object{"cmd": "urls", "items": items})
	case "candidate":
		raw := val(m, "raw")
		if raw == "" || len(utf16.Encode([]rune(raw))) > 1000000 {
			return nil
		}
		identity := func(code string) any { return builtin(object{"cmd": "identity", "name": LXMeta(code)["name"]}) }
		key := identity(raw)
		var id any
		for _, b := range list(m, "bundled") {
			if identity(val(b, "source")) == key {
				id = get(b, "id")
			}
		}
		if id == nil {
			return object{}
		}
		return object{"id": id, "script": builtin(object{"cmd": "sanitize", "id": id, "source": raw})}
	case "finish":
		completed := m["complete"] == true && integer(m["matched"]) > 0
		success := m["success"]
		ok := completed && m["failed"] != true
		status := "更新检查失败，保留现有音源，稍后自动重试"
		if ok {
			success = m["now"]
			status = fmt.Sprintf("已检查 %s，更新 %d 个音源 · 每周自动更新", val(m, "version"), integer(m["updated"]))
		} else if completed {
			status = "部分音源更新失败，保留旧版，稍后自动重试"
		}
		return object{"ok": ok, "status": status, "state": object{"attempt": m["now"], "success": success}}
	}
	return nil
}

func credentialPlan(m object) any {
	switch m["cmd"] {
	case "servers":
		ids := []int{}
		for i, v := range list(m, "sources") {
			if get(v, "type") == "WEBDAV" && str(v, "url") != "" {
				ids = append(ids, i)
			}
		}
		return ids
	case "read":
		return get(m, "server", "type") == "WEBDAV" && get(m, "server", "url") == m["url"] && get(m, "server", "username") == m["username"]
	case "change":
		m["cmd"] = "authorize"
		if dav(m) != true {
			return nil
		}
		switch m["operation"] {
		case "prepare":
			return "prepare"
		case "save":
			return "save"
		case "clear":
			return "clear"
		case "rollback":
			if m["applied"] == true {
				if m["hasOld"] == true {
					return "restore"
				}
				return "remove"
			}
			return "finish"
		case "commit":
			return "finish"
		}
	}
	return nil
}
