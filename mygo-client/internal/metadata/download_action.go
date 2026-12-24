package metadata

import (
	"encoding/json"
	"muses/mygo-client/internal/contract"
	"slices"
)

// 批量操作先校验整个请求，避免执行一部分才发现剩余条目格式错误。
func downloadAction(m object) any {
	op := val(m, "operation")
	id := m["id"]
	value := val(m, "value")
	out := object{"operation": op}
	fail := func(msg string) object { return object{"error": msg} }
	switch op {
	case "duplicate", "pause":
	case "startBatch":
		var tasks map[string]string
		if json.Unmarshal([]byte(value), &tasks) != nil || tasks == nil {
			return fail("下载批次无效")
		}
		// 任务顺序由队列决定，传回请求原文以保留参数顺序。
		out["batch"] = value
	case "retryScrapeBatch":
		var ids []string
		if json.Unmarshal([]byte(value), &ids) != nil || ids == nil {
			return fail("补传批次无效")
		}
		out["ids"] = ids
	case "favoriteBatch":
		var batch object
		if json.Unmarshal([]byte(value), &batch) != nil || batch == nil {
			return fail("收藏批次无效")
		}
		out["batch"] = value
	case "exportScrapeUpload", "retryScrapeUpload", "confirm", "decline", "remove", "export", "quality", "target":
		if id == nil {
			return fail("缺少任务编号")
		}
		out["id"] = id
		switch op {
		case "retryScrapeUpload":
			out["operation"] = "retryScrapeBatch"
			out["ids"] = []any{id}
		case "confirm", "decline":
			out["operation"] = "respond"
			out["proceed"] = op == "confirm"
		case "target", "quality":
			if op == "quality" && !slices.Contains(contract.QualityKeys(), value) {
				return fail("无效的下载音质")
			}
			out["operation"] = "configure"
			out[op] = value
			if op == "target" {
				out["failure"] = "任务状态已变更，无法调整保存位置"
			} else {
				out["failure"] = "任务状态已变更，无法调整音质"
			}
		}
	default:
		return fail("未知的下载操作")
	}
	return out
}
