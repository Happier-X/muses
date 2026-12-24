package metadata

import (
	"muses/mygo-client/internal/contract"
	"strconv"
)

// 传歌曲编号和索引即可维护预览，避免反复通过桥接复制歌词、封面。
func reviewControl(m object) any {
	switch m["cmd"] {
	case "row":
		label := val(m, "title")
		if m["active"] == true {
			label = "正在匹配：" + label
		} else if m["title"] == nil {
			label = "正在读取歌曲…"
		}
		return contract.ScrapePageStateMatching{Current: int32(integer(m["index"])), Total: int32(integer(m["total"])), CurrentItem: label}
	case "saved":
		id := val(m, "id")
		indices := []int{}
		for i, item := range list(m, "items") {
			if item != id {
				indices = append(indices, i)
			}
		}
		keep := func(k string) []string {
			ids := []string{}
			for _, v := range list(m, k) {
				if v != id {
					ids = append(ids, val(v))
				}
			}
			return ids
		}
		failed := keep("failed")
		return object{"retained": indices, "missing": keep("missing"), "failed": failed, "clear": len(failed) == 0}
	case "gate":
		body := obj(m, "body")
		id, action := val(body, "id"), val(body, "action")
		out := object{"id": id, "action": action}
		switch action {
		case "text", "textField", "cover", "lyrics", "toggle", "edit", "editFields", "setChecked":
			out["selection"] = true
		case "finishAi":
			seq, e := strconv.ParseInt(val(body, "seq"), 10, 32)
			if e != nil {
				out["error"] = "审核编号无效"
			}
			out["sequence"] = seq
			if body["error"] != nil {
				out["failure"] = val(body, "error")
			}
		case "lyricsPreview":
			if index, e := strconv.ParseInt(val(body, "index"), 10, 32); e == nil {
				out["index"] = index
			}
		case "lrcApi":
			out["value"] = val(body, "value")
		}
		switch {
		case body["id"] == nil:
			out["error"] = "缺少曲目编号"
		case action == "open":
			if m["writing"] == true {
				out["error"] = "请等待当前歌曲写回完成"
			}
			if body["queue"] != nil {
				out["queue"] = body["queue"]
			}
		case m["current"] != id:
			if action == "leave" {
				out["id"] = nil
			} else {
				out["error"] = "审核页已切换，请重新打开"
			}
		}
		return out
	case "check":
		if m["batch"] == true {
			if m["source"] == nil || m["source"] == "ONLINE" {
				return "请选择曲库中的本地或 WebDAV 曲目"
			}
		} else if m["source"] == nil {
			return "歌曲已不在曲库中"
		} else if m["source"] == "ONLINE" {
			return "在线曲目无法写回标签"
		}
		return nil
	case "diagnosis":
		if integer(m["expected"]) != integer(m["actual"]) {
			return nil
		}
		state := obj(m, "state")
		switch m["event"] {
		case "row":
			state["rows"] = append(list(state, "rows"), m["row"])
		case "fail":
			state["error"] = "来源诊断中断，已保留完成的结果"
		case "stop":
			state["running"] = false
		}
		return state
	case "issue":
		if m["busy"] != nil {
			return m["busy"]
		}
		return map[string]string{"load": "读取待刮削歌曲失败，请返回页面重试", "match": "匹配中断，已完成的结果已保留；返回队列可重新匹配", "missing": "所选歌曲已不在曲库中，请返回队列刷新", "refresh": "更新已完成，但队列刷新失败，请返回队列重试", "save": "应用失败，请检查文件或 WebDAV 连接后重试", "undo": "恢复曲库失败，请重试", "discard": "放弃撤销记录失败，请重试", "queue": "更新已完成，但队列刷新失败"}[val(m, "operation")]
	}
	return nil
}
