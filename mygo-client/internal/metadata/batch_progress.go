package metadata

import (
	"fmt"
	"slices"
)

func batchProgress(m object) any {
	switch m["cmd"] {
	case "pending":
		rows := list(m, "saved")
		if len(rows) == 0 {
			return nil
		}
		n := 0
		for _, saved := range rows {
			if saved != true {
				n++
			}
		}
		return object{"journalId": m["journalId"], "songCount": len(rows), "unconfirmedCount": n}
	case "cancel":
		if n := integer(m["confirmed"]); n > 0 {
			return fmt.Sprintf("已停止写回；已保存 %d 首仍可恢复标签，其余歌曲未写入", n)
		}
		return "已停止写回，本次没有歌曲写入文件"
	case "undo":
		if integer(m["failed"]) > 0 {
			return object{"error": scrapePage(m), "refresh": m["pending"]}
		}
		return object{"refresh": true, "queue": m["pending"] != true}
	}
	failed, missing := list(m, "failed"), list(m, "missing")
	done := map[string]bool{}
	out := object{}
	if m["cmd"] == "match" {
		id := val(m, "id")
		done[id] = true
		textFailed, coverFailed := m["textReason"] == "NETWORK", m["coverReason"] == "NETWORK"
		if m["song"] == nil {
			out["remove"] = true
		} else {
			if textFailed || coverFailed {
				out["retry"] = true
			}
			if m["hit"] != nil || m["coverUrl"] != nil {
				m["textFailed"], m["coverFailed"] = textFailed, coverFailed
				out["item"] = mergeCandidate(m)
			} else if !textFailed && !coverFailed {
				out["unmatched"] = true
			}
		}
	} else {
		ids := []string{}
		for _, v := range list(m, "results") {
			id := val(v, "songId")
			if get(v, "status") == "SUCCESS" && !done[id] {
				ids = append(ids, id)
				done[id] = true
			}
		}
		out["saved"] = ids
	}
	remove := func(v any) bool { return done[val(v)] }
	failed = slices.DeleteFunc(failed, remove)
	missing = slices.DeleteFunc(missing, remove)
	if out["retry"] == true {
		failed = append(failed, m["id"])
	}
	if out["unmatched"] == true {
		missing = append(missing, m["id"])
	}
	out["failed"], out["missing"] = failed, missing
	if len(failed) > 0 {
		out["message"] = fmt.Sprintf("%d 首网络请求失败或服务繁忙，可稍后重试", len(failed))
	}
	return out
}
