package metadata

import (
	"muses/mygo-client/internal/contract"
	"slices"
	"strings"
)

func routing(m object) any {
	platforms := []string{}
	keys := as[[]string](m["keys"])
	if len(keys) == 0 {
		keys = contract.QualityKeys()
	}
	requested := slices.Index(keys, val(m, "requested"))
	switch m["cmd"] {
	case "failure":
		root := val(m, "type")
		for _, raw := range list(m, "messages") {
			message := str(raw)
			if strings.Contains(message, "超时") || strings.Contains(strings.ToLower(message), "timeout") {
				return "下载失败：音源响应超时，请稍后重试或改用较低音质"
			}
			if message != "" {
				root = message
			}
		}
		detail := strings.Join(strings.Fields(root), " ")
		if detail == "" {
			return "下载失败，请检查音源与保存位置后重试"
		}
		return "下载失败：" + truncate(detail, 160)
	case "levels":
		if requested < 0 {
			return []string{}
		}
		keys = keys[:requested+1]
		slices.Reverse(keys)
		return keys
	case "empty":
		return "未导入任何音源脚本。"
	case "runtime", "supported":
		rows := []object{}
		for _, script := range list(m, "scripts") {
			keys := list(script, "platforms")
			qs := []any{}
			for i, decl := range list(script, "sources") {
				if i >= len(keys) {
					break
				}
				qs = append(qs, list(decl, "qualitys")...)
				k := val(keys[i])
				if get(script, "error") == nil && slices.Contains(list(decl, "actions"), any("musicUrl")) && !slices.Contains(platforms, k) {
					platforms = append(platforms, k)
				}
			}
			rows = append(rows, object{"id": get(script, "id"), "platforms": keys, "qualityKeys": qs, "loadError": get(script, "error")})
		}
		if m["cmd"] == "runtime" {
			return object{"scripts": rows}
		}
		return platforms
	case "source":
		source := obj(m, "source")
		name := val(source, "name")
		result := object{"name": name, "enabled": false}
		if source["error"] != nil {
			result["failure"] = name + ": " + val(source, "error")
		} else {
			result["enabled"] = slices.Contains(list(source, "declaration", "actions"), m["method"])
		}
		return result
	case "plan":
		var declarations []any
		failures := []string{}
		for _, src := range list(m, "sources") {
			if get(src, "error") != nil {
				failures = append(failures, val(src, "name")+": "+val(src, "error"))
				declarations = append(declarations, nil)
			} else {
				declarations = append(declarations, get(src, "declaration"))
			}
		}
		m["cmd"], m["declarations"] = "engines", declarations
		groups := []object{}
		for _, row := range routing(m).([][]int) {
			group := object{"attempts": row[1:]}
			if row[0] >= 0 {
				group["quality"] = keys[row[0]]
			}
			groups = append(groups, group)
		}
		return object{"groups": groups, "failures": failures}
	case "engines":
		rows := list(m, "declarations")
		groups := [][]int{}
		for q := requested; q >= -1; q-- {
			if q >= 0 && m["exact"] == true && q != requested {
				continue
			}
			group := []int{q}
			for i, row := range rows {
				if !slices.Contains(list(row, "actions"), any("musicUrl")) {
					continue
				}
				levels := list(row, "qualitys")
				if q < 0 && m["platform"] == "local" && len(levels) == 0 || q >= 0 && slices.Contains(levels, any(keys[q])) {
					group = append(group, i)
				}
			}
			if len(group) > 1 {
				if q < 0 {
					groups = append([][]int{group}, groups...)
				} else {
					groups = append(groups, group)
				}
			}
		}
		return groups
	case "platforms":
		for _, rows := range list(m, "scripts") {
			for _, r := range list(rows) {
				k := val(r, "key")
				if slices.Contains(list(r, "actions"), any("musicUrl")) && !slices.Contains(platforms, k) {
					platforms = append(platforms, k)
				}
			}
		}
		return platforms
	case "alternatives":
		platforms = as[[]string](m["platforms"])
		type ref struct{ platform, info string }
		key := func(r any) ref { return ref{val(r, "platform"), val(r, "musicInfoJson")} }
		seen := map[ref]bool{key(m["original"]): true}
		out := []int{}
		for i, r := range list(m, "items") {
			k := key(r)
			if !seen[k] && slices.Contains(platforms, k.platform) {
				seen[k] = true
				out = append(out, i)
			}
		}
		return out
	case "resolution":
		reason := "无法为源 '" + val(m, "platform") + "' " + val(m, "operation") + "。"
		if failures := as[[]string](m["failures"]); len(failures) > 0 {
			reason += "已尝试：" + strings.Join(failures, "；")
		}
		return reason
	case "result":
		a, b := obj(m, "actual"), obj(m, "fallback")
		if qualityReport(m)["warning"] != nil {
			if m["saved"] != true || a != nil && (b == nil || higherQuality(a, b)) {
				return "save"
			}
			return "next"
		}
		if a != nil && b != nil && higherQuality(b, a) {
			return "restore"
		}
		return "accept"
	case "retry":
		if m["preview"] == true && m["canRetry"] == true && integer(m["attempt"]) < 2 {
			return "repeat"
		}
		return "next"
	}
	return nil
}
