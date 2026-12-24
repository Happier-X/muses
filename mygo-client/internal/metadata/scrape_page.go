package metadata

import (
	"fmt"
	"strings"
)

func scrapePage(m object) any {
	switch m["cmd"] {
	case "undo":
		msg := fmt.Sprintf("已恢复 %d 首，%d 首未能恢复", integer(m["reverted"]), integer(m["failed"]))
		if n := integer(m["unconfirmed"]); n > 0 {
			return msg + fmt.Sprintf("，其中 %d 首写入状态未确认，请先核对文件；撤销记录已保留", n)
		}
		return msg + "，已保留撤销记录，请稍后重试"
	case "history":
		if integer(m["failed"]) > 0 || integer(m["reverted"]) != 1 {
			return "历史恢复未完成，记录已保留；请核对文件后重试"
		}
		return "已恢复标签，恢复前状态已保存为新版本"
	case "reviewQueue":
		ids := []string{}
		seen := map[string]bool{}
		for _, key := range []string{"items", "missing", "failed"} {
			for _, raw := range list(m, key) {
				id := val(raw)
				if !seen[id] {
					ids = append(ids, id)
					seen[id] = true
				}
			}
		}
		return ids
	}
	stage := val(m, "page")
	if stage == "" {
		stage = "queue"
		for _, key := range []string{"matching", "writing", "result"} {
			if m[key] != nil {
				stage = key
				m["data"] = m[key]
				break
			}
		}
		if m["revision"] != nil {
			stage = "preview"
		}
		if stage == "result" {
			m["remaining"] = len(list(m, "queued"))
		}
	}
	out := object{"stage": stage, "error": m["error"], "undoing": m["undo"] == true || m["restoring"] == true, "throttleMessage": m["throttle"], "remaining": m["remaining"], "reviewQueue": m["reviewQueue"], "reviewFirstId": m["first"]}
	if pending := obj(m, "pending"); pending != nil {
		pending["id"] = pending["journalId"]
		delete(pending, "journalId")
		out["pendingUndo"] = pending
	}
	data := obj(m, "data")
	switch stage {
	case "queue":
		out["queueIds"] = m["queued"]
	case "matching":
		for _, k := range []string{"current", "total", "currentItem"} {
			out[k] = data[k]
		}
	case "preview":
		out["revision"] = m["revision"]
		for _, key := range []string{"unmatched", "networkFailed"} {
			rows := []object{}
			for _, item := range list(m, key) {
				title := get(m, "titles", val(item))
				if title == nil {
					title = "待刮削歌曲"
				}
				rows = append(rows, object{"id": item, "title": title})
			}
			out[key] = rows
		}
	case "writing":
		out["total"] = data["count"]
	case "result":
		out["journalId"] = data["journalId"]
		rows := []object{}
		for _, r := range list(data, "results") {
			id := val(r, "songId")
			title := get(data, "titles", id)
			if title == nil {
				title = "已处理歌曲"
			}
			detail := get(r, "error")
			if detail == nil {
				detail = get(r, "fileResult", "message")
			}
			rows = append(rows, object{"id": id, "title": title, "detail": detail, "fileCode": get(r, "fileResult", "code"), "coverSkipped": get(r, "coverSkipped"), "status": strings.ReplaceAll(strings.ToLower(val(r, "status")), "_", "-")})
		}
		out["results"] = rows
	}
	return out
}
