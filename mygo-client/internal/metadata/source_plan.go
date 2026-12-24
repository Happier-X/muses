package metadata

import "strings"

func sourcePlan(m object) any {
	switch m["cmd"] {
	case "builtins":
		return object{"enabled": m["enabled"], "status": m["status"]}
	case "validate":
		if m["blank"] == true {
			return "脚本内容为空"
		}
		if integer(m["size"]) > 2<<20 {
			return "脚本超过 2 MiB"
		}
		return nil
	case "confirm":
		if m["expected"] == nil || m["expected"] != m["token"] || m["expired"] == true {
			return "脚本校验已失效，请重新校验"
		}
		return nil
	case "remove":
		online := get(m, "source", "type") == "ONLINE"
		name := val(m, "name")
		if online {
			name = val(m, "source", "name")
		}
		return object{"remove": online, "clear": m["id"] == m["pending"], "message": "已删除「" + name + "」"}
	case "toggle":
		if m["saved"] != true || m["enabled"] != m["current"] {
			return object{"error": "保存音源状态失败"}
		}
		if m["enabled"] == true {
			return object{"message": "已启用在线音源"}
		}
		return object{"message": "已停用在线音源"}
	case "runtime":
		out := []object{}
		for _, s := range list(m, "rows") {
			platforms := []any{}
			quality := []any{}
			for _, pair := range list(s, "sources") {
				platforms = append(platforms, at(pair, 0))
				quality = append(quality, list(at(pair, 1))...)
			}
			out = append(out, object{"id": get(s, "id"), "platforms": platforms, "qualityKeys": quality, "loadError": get(s, "error")})
		}
		return object{"scripts": out}
	case "stage":
		if len(list(m, "platforms")) == 0 {
			return object{"error": "脚本未声明可用的在线音源"}
		}
		name := val(m, "previous")
		if name == "" {
			name = first(str(m, "name"), "自定义音源")
		}
		return object{"ttlSeconds": 600, "token": m["token"], "name": name, "platforms": m["platforms"]}
	case "save", "rename":
		name := str(m, "name")
		if name == "" {
			name = val(m, "default")
		}
		if strings.TrimSpace(name) == "" {
			return object{"error": "请输入音源名称"}
		}
		old := obj(m, "old")
		if old != nil && old["type"] != "ONLINE" {
			return object{"error": "该音源无法编辑"}
		}
		if m["conflict"] == true {
			return object{"error": "该脚本已发生变化，请重新检查更新"}
		}
		if old == nil {
			old = object{"id": m["id"], "type": "ONLINE", "path": m["id"], "createdAt": m["now"]}
		}
		old["updatedAt"] = m["now"]
		old["name"] = name
		verb := "已更新"
		if m["new"] == true {
			verb = "已导入"
		}
		out := object{"source": old, "message": verb + "「" + name + "」", "clear": m["pending"] == m["id"]}
		if m["cmd"] == "save" {
			if m["new"] == true {
				out["rollback"] = "delete"
				out["write"] = true
				out["enabled"] = true
			} else if m["changed"] == true {
				out["rollback"] = "restore"
				out["write"] = true
				out["enabled"] = m["enabled"]
			}
		}
		return out
	}
	return nil
}
