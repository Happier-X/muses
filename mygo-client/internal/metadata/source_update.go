package metadata

import (
	"encoding/json"
	"fmt"
	"unicode/utf16"
)

func sourceUpdate(m object) any {
	switch m["cmd"] {
	case "http":
		return `{"timeout":20000,"headers":{"User-Agent":"Muses","Accept":"application/vnd.github+json"}}`
	case "response":
		var response object
		if !decode([]byte(val(m, "response")), &response) || integer(response["statusCode"]) != 200 {
			return nil
		}
		return response["body"]
	case "poll":
		step := updateStep(m)
		if step["next"] == nil {
			return step
		}
		// 只把下一步需要的参数暴露给宿主。进度游标不重复传输脚本文本。
		out := object{"next": step["next"], "status": step["status"], "url": step["url"], "item": step["item"]}
		delete(step, "item")
		out["cursor"] = step
		return out
	case "step":
		return updateStep(m)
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

// 更新过程只在客户端保存短期进度。宿主负责可取消的请求和 QuickJS 校验，不把脚本与更新记录一同保存。
func updateStep(m object) object {
	const base = "https://api.github.com/repos/guoyue2010/lxmusic-/contents"
	step := obj(m, "step")
	if step == nil {
		step = sourceUpdate(object{"cmd": "begin", "now": m["now"], "previous": m["previous"]}).(object)
		if step["wait"] != nil {
			return step
		}
		step["now"] = m["now"]
		step["next"] = "directory"
		step["url"] = base
		return step
	}
	finish := func(complete bool) object {
		step["cmd"] = "finish"
		step["complete"] = complete
		result := sourceUpdate(step).(object)
		result["refresh"] = integer(step["matched"]) > 0
		return result
	}
	failed := m["outcome"] == "failed"
	switch step["next"] {
	case "directory":
		if failed {
			return finish(false)
		}
		version := sourceUpdate(object{"cmd": "directory", "raw": m["raw"]})
		if version == nil {
			return finish(false)
		}
		step["version"] = version
		step["next"] = "scripts"
		step["url"] = base + "/" + val(step, "version")
		return step
	case "scripts":
		if failed {
			return finish(false)
		}
		urls, ok := sourceUpdate(object{"cmd": "scripts", "raw": m["raw"]}).([]string)
		if !ok {
			return finish(false)
		}
		step["urls"] = as[[]any](urls)
	case "candidate":
		if failed {
			step["failed"] = true
			break
		}
		item, ok := sourceUpdate(object{"cmd": "candidate", "raw": m["raw"], "bundled": m["bundled"]}).(object)
		if !ok {
			step["failed"] = true
			break
		}
		if item["id"] != nil {
			step["next"] = "install"
			step["item"] = item
			return step
		}
	case "install":
		delete(step, "item")
		if m["outcome"] != "missing" {
			step["matched"] = integer(step["matched"]) + 1
		}
		if m["outcome"] == "updated" {
			step["updated"] = integer(step["updated"]) + 1
		}
		if failed {
			step["failed"] = true
		}
	default:
		return finish(false)
	}
	urls := list(step, "urls")
	if len(urls) == 0 {
		return finish(true)
	}
	step["next"] = "candidate"
	step["url"], step["urls"] = urls[0], urls[1:]
	return step
}
