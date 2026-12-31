package metadata

import (
	"slices"
	"strconv"
	"strings"
)

func reviewCommand(m object) any {
	body := obj(m, "body")
	op := val(body, "action")
	state := val(m, "state")
	fail := func(msg string) object { return object{"error": msg} }
	ready := state == "review" || state == "empty"
	out := object{}
	keyword := object{}
	for _, field := range fields {
		keyword[field] = val(body, field)
	}
	switch op {
	case "", "open", "stopDiagnostics", "cancelAi":
		return out
	case "leave":
		if state == "writing" {
			return fail("请等待当前歌曲写回完成")
		}
		if body["title"] != nil {
			out["keyword"] = keyword
		}
	case "diagnose", "metadataSource", "lyricsSource", "lrcApi":
		if !ready {
			return fail("请等待当前操作结束")
		}
		if op == "diagnose" {
			title := str(m, "title")
			if body["title"] != nil {
				out["keyword"] = keyword
				title = str(body, "title")
			}
			if title == "" {
				return fail("请输入歌名或搜索词")
			}
		}
		if op == "metadataSource" || op == "lyricsSource" {
			idx := slices.Index(cloudKeys(op == "lyricsSource"), val(body, "value"))
			if idx < 0 {
				if op == "metadataSource" {
					return fail("无效的歌曲信息来源")
				}
				return fail("无效的歌词来源")
			}
			out["source"] = idx
		}
	case "clearSavedDraft":
		if state != "success" {
			return fail("歌曲尚未写回")
		}
	case "search", "saveKeywords":
		if state == "writing" {
			return fail("写回正在进行")
		}
		if op == "search" && str(body, "title") == "" {
			return fail("请输入歌名或搜索词")
		}
		if op == "saveKeywords" && !ready {
			return fail("请先加载审核候选")
		}
		out["keyword"] = keyword
	default:
		if state != "review" {
			return fail("请先等待候选加载")
		}
		if val(body, "revision") != val(m, "revision") {
			return fail("候选已经变更，请重新确认")
		}
		switch op {
		case "matchAi", "retrySources", "lyricsPreview":
		case "finishAi":
			choice := func(k string) object {
				var index any
				if i, e := strconv.Atoi(val(body, k+"Index")); e == nil && i >= 0 && i < 12 {
					index = i
				}
				return object{"index": index, "reason": truncate(body[k+"Reason"], 320)}
			}
			if body["error"] == nil {
				out["decision"] = object{"text": choice("text"), "lyrics": choice("lyrics")}
			}
		case "apply":
			if m["retrying"] == true {
				return fail("请等待失败来源重试完成")
			}
			if m["matching"] == true {
				return fail("请先等待或取消 AI 匹配")
			}
		case "text", "textField", "cover", "lyrics", "toggle", "edit", "editFields", "setChecked":
			field := val(body, "field")
			if (op == "edit" || op == "textField") && !slices.Contains(fields, field) {
				return fail("无效字段")
			}
			if op == "textField" {
				op = "field"
			}
			index, e := strconv.Atoi(val(body, "index"))
			if e != nil {
				index = -1
			}
			row := obj(m, "review")
			if row == nil {
				return fail("请先等待候选加载")
			}
			selectField := func(cmd, field, value string) {
				if next := reviewFlow(object{"cmd": cmd, "field": field, "input": value, "index": index, "state": row}, "review"); next != nil {
					row = obj(next)
					out["next"] = row
				}
			}
			switch op {
			case "editFields":
				for _, key := range fields {
					selectField("edit", key, val(body, key))
				}
			case "setChecked":
				checked, ok := body["checked"].(bool)
				if !ok {
					return fail("无效的勾选状态")
				}
				chosen := list(row, "checkedFields")
				if checked {
					for _, key := range available(row) {
						chosen = uniq(chosen, key)
					}
				} else {
					chosen = []any{}
				}
				row["checkedFields"] = chosen
				out["next"] = row
			default:
				selectField(op, field, val(body, "value"))
			}
		default:
			return fail("未知的单曲审核操作")
		}
	}
	return out
}
func checkSelection(m object) any {
	selected := obj(m, "fields")
	rows := list(m, "items")
	if len(selected) == 0 || len(selected) != len(rows) {
		return nil
	}
	changes := make(object, len(rows))
	for _, v := range rows {
		row := obj(v)
		id := val(row, "songId")
		names := list(selected, id)
		current := obj(m, "current", id)
		if len(names) == 0 || current == nil || changes[id] != nil {
			return nil
		}
		allowed := batchAvailable(row)
		for _, raw := range names {
			k := val(raw)
			if !slices.Contains(allowed, any(k)) {
				return nil
			}
			if k == "cover" {
				k = "coverUri"
			}
			if current[k] != row["current"+upper(k)] {
				return nil
			}
		}
		changes[id] = batchPatch(row, names)
	}
	return changes
}
func canApply(m object) any {
	song := obj(m, "song")
	return song["sourceType"] != "LOCAL" || strings.HasPrefix(strings.ToLower(val(song, "path")), "content:") || m["revision"] != nil && m["changed"] != true
}
