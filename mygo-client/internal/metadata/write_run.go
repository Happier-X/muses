package metadata

import (
	"muses/mygo-client/internal/contract"
	"slices"
)

// 计划用下标引用原始歌曲。批次中不传递封面字节或完整歌词。
func writeRun(m object) any {
	switch m["cmd"] {
	case "select":
		ids := map[string]bool{}
		for _, v := range list(m, "checked") {
			ids[val(v)] = true
		}
		selected := []int{}
		for i, v := range list(m, "ids") {
			if ids[val(v)] {
				selected = append(selected, i)
			}
		}
		return selected
	case "snapshot":
		if m["before"] != nil && m["before"] != m["after"] {
			return object{"error": "建立历史快照期间文件已变化，请重新审核"}
		}
		cover := m["known"] == true && (m["fields"] == nil || slices.Contains(list(m, "fields"), any("cover")))
		return object{"save": cover && m["bytes"] == true, "absent": cover && m["bytes"] != true}
	case "schedule":
		kinds := list(m, "types")
		p := writePlan(object{"cmd": "batch", "types": kinds}).(contract.WriteBatch)
		plan := contract.WriteSchedule{Journal: p.Journal, Snapshots: p.Snapshots, Groups: []contract.WriteGroup{}}
		for batch := range slices.Chunk(p.Local, int(p.Parallel)) {
			plan.Groups = append(plan.Groups, contract.WriteGroup{Limit: int32(len(batch)), Items: batch})
		}
		if len(p.Remote) > 0 {
			plan.Groups = append(plan.Groups, contract.WriteGroup{Limit: 1, Items: p.Remote})
		}
		return plan
	case "log":
		songs := object{}
		for _, k := range []string{"original", "prepared"} {
			for _, s := range list(m, k) {
				songs[val(s, "id")] = s
			}
		}
		m["songs"] = songs
		return records(m)
	case "save":
		if get(m, "file", "ok") != true || m["song"] == nil {
			return nil
		}
		return updateSong(obj(m, "song"), obj(m, "changes"), m["written"] == true)
	case "restore":
		m["cmd"] = "revert"
		plan := obj(writePlan(m))
		if plan == nil {
			return nil
		}
		patch := as[contract.ScrapeChanges](plan["changes"])
		plan["write"] = patch != (contract.ScrapeChanges{})
		plan["snapshot"] = val(plan, "key") != ""
		return plan
	case "history":
		result := obj(writePlan(m))
		if result["error"] != nil {
			return result
		}
		if a := obj(m, "audit"); a != nil {
			a["coverWritten"] = get(m, "entry", "coverWritten")
			result["audit"] = object{"version": 1, "journalId": "journal-" + scriptToken(), "entries": []object{a}}
		}
		return result
	case "preview":
		if m["before"] != m["after"] {
			return object{"error": "预览期间文件已变化，请重试"}
		}
		return object{"preview": object{"journalId": m["journalId"], "entry": m["entry"], "current": m["song"], "revision": m["before"], "currentValues": beforeTags(obj(m, "song"), obj(m, "tags")), "coverPreviewUri": m["uri"]}}
	case "locate":
		i := slices.Index(decodedStrings(m["journals"]), val(m, "journalId"))
		if i < 0 {
			return -1
		}
		return i
	}
	return nil
}
