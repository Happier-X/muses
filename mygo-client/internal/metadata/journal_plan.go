package metadata

// 只传记录编号、保存标志与字节数，歌词和图片不参与历史排序。
func journalPlan(m object) any {
	switch m["cmd"] {
	case "history":
		rows := []object{}
		seen := map[string]bool{}
		for i, row := range list(m, "rows") {
			id := val(row, "id")
			if seen[id] {
				continue
			}
			seen[id] = true
			indices := []int{}
			for j, saved := range list(row, "saved") {
				if saved == true {
					indices = append(indices, j)
				}
			}
			if len(indices) > 0 {
				rows = append(rows, object{"index": i, "confirmed": indices})
			}
			if len(rows) == 20 {
				break
			}
		}
		return rows
	case "archive":
		size := int64(0)
		keep := []int{}
		for i, n := range list(m, "sizes") {
			size += longValue(n)
			if size > 8<<20 {
				break
			}
			keep = append(keep, i)
		}
		return keep
	case "replace":
		if m["current"] == nil || m["current"] != m["expected"] || m["unchanged"] != true {
			return "ignore"
		}
		if m["replacement"] == true {
			return "replace"
		}
		return "remove"
	case "draft":
		if longValue(m["size"]) > 4<<20 {
			return nil
		}
		return "scrape_review_draft_" + val(m, "id")
	case "draftResult":
		unresolved := []string{}
		for _, v := range list(m, "failed") {
			if v != m["id"] {
				unresolved = append(unresolved, val(v))
			}
		}
		if m["ok"] != true {
			unresolved = append(unresolved, val(m, "id"))
		}
		return unresolved
	}
	return nil
}
