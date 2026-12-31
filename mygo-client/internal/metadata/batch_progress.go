package metadata

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"slices"
	"strings"
)

func batchProgress(m object) any {
	switch m["cmd"] {
	case "intent":
		return batchIntent(m)
	case "query":
		song := as[contract.Song](m["song"])
		text := contract.OnlineTextQuery{SongId: song.Id, Title: song.Title, Path: &song.Path, Artist: song.Artist, Album: song.Album, MetaSources: song.MetaSources}
		if song.DurationSec > 0 {
			n := float64(song.DurationSec)
			text.DurationSec = &n
		}
		return contract.MatchRequest{Text: text, Cover: contract.OnlineCoverQuery{SongId: song.Id, Title: song.Title, Artist: song.Artist, Album: song.Album}}
	case "status":
		n, i := integer(m["count"]), integer(m["index"])
		if n < 1 {
			return nil
		}
		label := "准备匹配…"
		failed := []string{}
		if m["retry"] == true {
			failed = decodedStrings(m["failed"])
		}
		if i >= 0 {
			label = first(str(m, "title"), "正在读取歌曲…")
		}
		status := contract.BatchStatus{Label: label, Count: int32(n), Current: int32(max(0, i)), Failed: failed}
		if len(failed) > 0 {
			msg := fmt.Sprintf("%d 首网络请求失败或服务繁忙，可稍后重试", len(failed))
			status.Message = &msg
		}
		return status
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
	out := object{}
	if m["cmd"] == "match" {
		out["outcome"] = "done"
		if match := obj(m, "match"); match != nil {
			text, cover := obj(match, "first"), obj(match, "second")
			m["hit"], m["confidence"], m["coverUrl"] = text["hit"], text["confidence"], cover["remoteUrl"]
			m["textReason"], m["coverReason"] = text["reason"], cover["reason"]
		}
		textFailed, coverFailed := m["textReason"] == "NETWORK", m["coverReason"] == "NETWORK"
		if m["song"] == nil {
			out["remove"] = true
		} else {
			if textFailed || coverFailed {
				out["outcome"] = "retry"
			}
			if m["hit"] != nil || m["coverUrl"] != nil {
				m["textFailed"], m["coverFailed"] = textFailed, coverFailed
				out["item"] = mergeCandidate(m)
			} else if !textFailed && !coverFailed {
				out["outcome"] = "unmatched"
			}
		}
		out["failed"], out["missing"] = []string{}, []string{}
		return out
	}
	// 中止和正常完成都只合并已返回的结果。未执行的重试仍留在原来的队列。
	touched := map[string]int{}
	remove := func(v any) bool { return touched[val(v)] != 0 }
	if m["cmd"] == "settle" {
		ids, outcomes := list(m, "ids"), list(m, "outcomes")
		for i, id := range ids[:min(len(ids), len(outcomes))] {
			touched[val(id)] = i + 1
		}
		failed = slices.DeleteFunc(failed, remove)
		missing = slices.DeleteFunc(missing, remove)
		for i, status := range outcomes[:min(len(ids), len(outcomes))] {
			id := val(ids[i])
			if touched[id] != i+1 {
				continue
			}
			switch status {
			case "retry":
				failed = append(failed, id)
			case "unmatched":
				missing = append(missing, id)
			}
		}
	} else {
		ids := []string{}
		for _, v := range list(m, "results") {
			id := val(v, "songId")
			if get(v, "status") == "SUCCESS" && touched[id] == 0 {
				ids = append(ids, id)
				touched[id] = 1
			}
		}
		out["saved"] = ids
		retained := []int{}
		for i, id := range list(m, "items") {
			if !remove(id) {
				retained = append(retained, i)
			}
		}
		out["retained"] = retained
		failed = slices.DeleteFunc(failed, remove)
		missing = slices.DeleteFunc(missing, remove)
	}
	out["failed"], out["missing"] = failed, missing
	if len(failed) > 0 {
		out["message"] = fmt.Sprintf("%d 首网络请求失败或服务繁忙，可稍后重试", len(failed))
	}
	return out
}

// 批量页的命令入口。界面按钮和宿主直接调用使用相同的页态、并发与恢复判断。
func batchIntent(m object) any {
	op, page := val(m, "operation"), val(m, "page")
	busy := m["undoing"] == true
	effect := object{"effect": op}
	switch op {
	case "start", "retry", "retryThrottled":
		retry := op != "start"
		if busy || m["running"] == true || retry && page != "preview" || !retry && page != "queue" {
			return nil
		}
		ids := list(m, "queued")
		switch op {
		case "retry":
			ids = []any{m["id"]}
		case "retryThrottled":
			ids = list(m, "failed")
		}
		if len(ids) == 0 {
			return nil
		}
		effect["effect"] = "match"
		effect["retry"] = retry
		effect["ids"] = ids
		effect["start"] = batchProgress(object{"cmd": "status", "count": len(ids), "retry": retry, "failed": m["failed"], "index": -1})
	case "reviewWritebackFailure":
		if page != "result" || busy {
			return nil
		}
		effect["id"] = m["id"]
	case "stop":
		if page != "matching" {
			return nil
		}
	case "queue":
		if page == "writing" || busy {
			return nil
		}
	case "stopWriteback":
		if page != "writing" {
			return nil
		}
	case "undoLast", "undoPending":
		if busy {
			return nil
		}
		id := val(m, "journal")
		if op == "undoPending" {
			id = val(m, "pending")
			effect["pending"] = true
		} else if page != "result" {
			return nil
		}
		if strings.TrimSpace(id) == "" {
			return nil
		}
		effect["effect"] = "undo"
		effect["id"] = id
	case "startReviewQueue":
		if page != "preview" {
			return nil
		}
		m["cmd"] = "reviewQueue"
		ids := scrapePage(m).([]string)
		if len(ids) == 0 {
			return nil
		}
		effect["ids"] = ids
	default:
		return nil
	}
	return effect
}
