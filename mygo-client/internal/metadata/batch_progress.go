package metadata

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"slices"
)

func batchProgress(m object) any {
	switch m["cmd"] {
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
			failed = as[[]string](m["failed"])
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
	done := map[string]bool{}
	out := object{}
	if m["cmd"] == "match" {
		id := val(m, "id")
		done[id] = true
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
