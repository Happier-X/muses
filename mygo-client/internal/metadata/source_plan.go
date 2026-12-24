package metadata

import "strings"

func sourcePlan(m object) any {
	switch m["cmd"] {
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
		return object{"token": m["token"], "name": name, "platforms": m["platforms"]}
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
		return object{"source": old, "message": verb + "「" + name + "」"}
	}
	return nil
}
