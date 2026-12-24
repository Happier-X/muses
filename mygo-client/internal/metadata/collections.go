package metadata

import (
	"encoding/json"
	"math/rand/v2"
	"sort"
	"strconv"

	"muses/mygo-client/internal/contract"
)

// DataStore 仅持有事务，同一份解码规则同时用于旧快照、列表读取和编辑。
func storedRows(raw string, field string) []any {
	var doc object
	if !json.Valid([]byte(raw)) || !decode([]byte(raw), &doc) {
		return nil
	}
	return list(doc, field)
}

func queueRecords(m object) any {
	op := val(m, "operation")
	keys := list(m, "keys")
	set := map[string]bool{}
	for _, key := range keys {
		set[val(key)] = true
	}
	rows := []contract.ScrapeQueueItem{}
	positions := map[string]int{}
	count := 0
	for _, v := range storedRows(val(m, "raw"), "items") {
		row := writebackRow("queue", obj(v), false)
		if row == nil {
			continue
		}
		item := contract.ScrapeQueueItem{SongId: val(row, "songId"), AddedAt: val(row, "addedAt")}
		id := item.SongId
		if op == "remove" && set[id] || op == "keep" && !set[id] || op == "clear" {
			count++
			continue
		}
		if i, ok := positions[id]; ok && op == "add" {
			rows[i] = item
			continue
		}
		positions[id] = len(rows)
		rows = append(rows, item)
	}
	if op == "add" {
		for _, v := range keys {
			id := val(v)
			if id == "" {
				continue
			}
			item := contract.ScrapeQueueItem{SongId: id, AddedAt: val(m, "at")}
			if i, ok := positions[id]; ok {
				rows[i] = item
				continue
			}
			count++
			positions[id] = len(rows)
			rows = append(rows, item)
		}
	}
	if op == "contains" {
		_, found := positions[val(m, "id")]
		return found
	}
	result := object{"count": count, "items": rows}
	if count > 0 || op == "add" {
		result["save"] = object{"version": "1", "items": rows}
	}
	return result
}

func historyRecords(m object) any {
	rows := []object{}
	for _, v := range storedRows(val(m, "raw"), "entries") {
		if row := writebackRow("history", obj(v), false); row != nil {
			rows = append(rows, row)
		}
	}
	added := list(m, "append")
	now := val(m, "at")
	for i, v := range added {
		row := obj(v)
		row["id"] = "hist-" + now + "-" + strconv.Itoa(i) + "-" + strconv.FormatUint(uint64(rand.Uint32()>>1), 36)
		row["at"] = now
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return val(rows[i], "at") > val(rows[j], "at") })
	if m["clear"] == true {
		if len(rows) == 0 {
			return nil
		}
		rows = rows[:0]
	} else if len(added) == 0 {
		return rows
	}
	if len(rows) > 200 {
		rows = rows[:200]
	}
	for _, row := range rows {
		enumWire(row, "status", true, "success", "file-failed", "failed")
		if row["status"] == nil {
			return nil
		}
	}
	return object{"version": "1", "entries": rows}
}
