package metadata

import (
	"muses/mygo-client/internal/contract"
	"slices"
	"strings"
)

// 验证完成后才发出操作序列。撤销必须重新读取队列、再次核对日志编号。
func scrapeCommand(m object) any {
	result := obj(validateScrape(m))
	if result["error"] != nil {
		return result
	}
	cmd := val(result, "cmd")
	body := obj(m, "body")
	steps := []string{cmd}
	switch cmd {
	case "":
		steps = []string{}
	case "start":
		steps = []string{"reload", "start"}
	case "queue":
		steps = []string{"queue", "reload"}
	case "refreshQueue":
		steps = []string{"reload"}
	case "undo":
		steps = []string{"reload", "verifyUndo"}
	case "undoLast", "undoPending":
		steps = []string{"dismissError", cmd}
	case "toggleChecked", "toggleField":
		// 版本已核对，复用传入的编号定位候选。重复编号仍更新所有匹配行。
		items := list(m, "items")
		id, ok := body["id"].(string)
		index := slices.Index(items, any(id))
		switch {
		case !ok || index < 0:
			steps = []string{}
		case slices.Contains(items[index+1:], any(id)):
			steps = []string{"edit"}
		default:
			result["index"] = index
			steps = []string{"editOne"}
		}
	case "setAllChecked", "setAllFields", "selectFields":
		steps = []string{"edit"}
	case "history", "historyPreview", "historyCover", "restoreHistory":
		steps = []string{"history"}
	}
	switch cmd {
	case "enqueue", "remove", "retry", "advanceReview", "reviewWritebackFailure", "historyPreview":
		if body["id"] == nil {
			return object{"error": "缺少曲目编号"}
		}
		result["id"] = val(body, "id")
	}
	if cmd == "historyPreview" {
		if body["journalId"] == nil {
			return object{"error": "缺少历史记录编号"}
		}
		result["journal"] = val(body, "journalId")
	}
	result["steps"] = steps
	return result
}

func validateScrape(m object) any {
	body := obj(m, "body")
	cmd, id := val(body, "action"), val(body, "id")
	fail := func(reason string) object { return object{"error": reason} }
	changed := "匹配预览已变更，请刷新后重新查看"
	journal := "撤销记录已变更，请刷新后重新确认"
	switch cmd {
	case "enqueue", "remove", "clear", "start", "discardPendingUndo", "historyPreview", "historyCover", "restoreHistory":
		if m["queue"] != true {
			return fail("请先返回待匹配队列")
		}
		if m["restoring"] == true {
			return fail("请等待历史恢复完成")
		}
		switch cmd {
		case "discardPendingUndo":
			if m["busy"] == true || body["id"] == nil || m["pending"] != id {
				return fail(journal)
			}
		case "historyPreview", "historyCover", "restoreHistory":
			if m["busy"] == true {
				return fail("请等待当前恢复结束")
			}
			if cmd != "historyPreview" && (m["token"] == nil || val(m, "token") != val(body, "token")) {
				return fail("恢复预览已失效，请重新核对")
			}
		}
	case "refreshQueue":
		if m["queue"] != true {
			cmd = ""
		}
	case "toggleChecked", "toggleField", "setAllChecked", "setAllFields", "selectFields", "startReviewQueue", "review", "apply":
		if cmd == "apply" {
			changed = "匹配预览已变更，请刷新后重新确认"
			if m["busy"] == true || m["restoring"] == true {
				return fail(changed)
			}
		}
		if m["revision"] == nil || val(m, "revision") != val(body, "revision") {
			return fail(changed)
		}
		if cmd == "apply" {
			fields := obj(body, "fields")
			if len(fields) == 0 {
				return fail("所选字段已变更，请重新确认")
			}
			// 按预览顺序分批查库，宿主只需按本批编号取字段，避免每批遍历全部选择。
			const batchSize = 32
			var batches []contract.ScrapeSelectionBatch
			seen := make(map[string]bool, len(fields))
			items := list(m, "items")
			order := make([]int32, 0, len(fields))
			for i, k := range items {
				id := val(k)
				if _, ok := fields[id]; !ok {
					continue
				}
				if seen[id] {
					return fail("所选字段已变更，请重新确认")
				}
				if len(seen)%batchSize == 0 {
					batches = append(batches, contract.ScrapeSelectionBatch{})
				}
				seen[id] = true
				part := &batches[len(batches)-1]
				part.Indices = append(part.Indices, int32(i))
				part.IDs = append(part.IDs, id)
				order = append(order, int32(i))
			}
			if len(seen) != len(fields) {
				return fail("所选字段已变更，请重新确认")
			}
			// 原预览每 64 行返回一个变更映射，JSON 编码按歌曲编号排序。保留该写回顺序。
			slices.SortFunc(order, func(a, b int32) int {
				if a/64 != b/64 {
					return int(a/64 - b/64)
				}
				return strings.Compare(val(items[a]), val(items[b]))
			})
			return object{"cmd": cmd, "batches": batches, "order": order}
		}
		if cmd == "review" {
			i := slices.Index(list(m, "items"), any(id))
			if i < 0 {
				return fail("候选已不存在")
			}
			return object{"cmd": cmd, "index": i}
		}
	case "undo":
		if m["busy"] == true || m["running"] == true || m["restoring"] == true {
			return fail("请等待当前操作结束")
		}
		if m["refreshed"] == true {
			if strings.TrimSpace(id) == "" || m["result"] != id && m["pending"] != id {
				return fail(journal)
			}
			if m["result"] == id {
				cmd = "undoLast"
			} else {
				cmd = "undoPending"
			}
		}
	case "", "history", "stop", "queue", "retry", "dismissError", "retryThrottled", "advanceReview", "cancelReviewQueue", "reviewWritebackFailure", "stopWriteback":
	default:
		return fail("未知的刮削操作")
	}
	return object{"cmd": cmd}
}

func reviewLifecycle(m object) any {
	s := obj(m, "state")
	switch m["cmd"] {
	case "navigation":
		m["cmd"] = "navigation"
		ids := as[[]string](discover(m))
		out := object{"queue": ids}
		if i := slices.Index(ids, val(m, "id")); i >= 0 && i+1 < len(ids) {
			out["next"] = ids[i+1]
		}
		return out
	case "diagnose":
		if m["busy"] == true || str(m, "keyword", "title") == "" {
			return nil
		}
		out := object{"songId": m["id"], "durationSec": m["duration"]}
		for _, key := range []string{"title", "artist", "album"} {
			if v := str(m, "keyword", key); v != "" {
				out[key] = v
			}
		}
		return out
	case "search":
		m["cmd"] = "review"
		switch discover(m) {
		case "network":
			return object{"error": "部分来源请求失败，请检查网络后重试", "failures": true}
		case "empty":
			return object{"error": "暂无匹配"}
		}
		kw := obj(m, "keyword")
		for _, k := range []string{"title", "artist", "album"} {
			kw[k] = str(kw, k)
		}
		return object{"keyword": kw}
	case "apply":
		if s["retryingFailures"] == true || m["matching"] == true || len(list(s, "checkedFields")) == 0 {
			return nil
		}
		if canApply(object{"song": s["song"], "changed": s["draftBaselineChanged"], "revision": m["revision"]}) != true {
			return object{"expired": true, "error": "无法沿用审核时的文件版本，请重新搜索并审核后保存"}
		}
		changes := obj(reviewFlow(m, "changes"))
		for _, v := range changes {
			if v != nil {
				return object{"changes": changes}
			}
		}
		return object{"error": "所选内容与现有信息一致，无需保存"}
	case "finish":
		row := obj(m, "row")
		if row["status"] == "SUCCESS" {
			return object{"coverSkipped": row["coverSkipped"] == true}
		}
		expired := false
		switch get(row, "fileResult", "code") {
		case "review_changed", "file_changed", "review_check_unsupported":
			expired = true
		}
		reason := row["error"]
		if reason == nil {
			reason = get(row, "fileResult", "message")
		}
		if reason == nil {
			reason = "文件未保存，请重试"
		}
		return object{"expired": expired, "error": reason}
	}
	return nil
}
