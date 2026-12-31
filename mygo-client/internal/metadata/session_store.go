package metadata

import (
	"encoding/json"
	"muses/mygo-client/internal/contract"
	"strconv"
)

// 持久化时由 Go 决定哪些键发生变化，宿主在原事务中一次提交。
func sessionStore(m object) any {
	switch m["cmd"] {
	case "timeline":
		// 直接返回持久化字符串，避免宿主先构造两份队列对象再传回 Go。
		ids := list(m, "queue")
		items := make([]contract.QueueItem, len(ids))
		unique := make([]string, 0, len(ids))
		seen := make(map[string]bool, len(ids))
		for i, raw := range ids {
			id := val(raw)
			items[i].SongId = id
			if !seen[id] {
				unique = append(unique, id)
				seen[id] = true
			}
		}
		snapshot := object{"version": "1", "items": items, "originalOrder": items, "onlineSongs": playingOnline.saved(unique),
			"currentIndex": val(m, "index"), "positionMs": strconv.FormatInt(max(0, longValue(m["position"])), 10)}
		if current := val(m, "current"); current != "" {
			snapshot["currentSongId"] = current
		}
		out := map[string]string{"snapshot": jsJSON(snapshot)}
		if m["config"] != nil {
			out["config"] = jsJSON(playback(object{"cmd": "writeConfig", "doc": m["config"]}))
		}
		return out
	case "read", "config", "remove":
		var doc object
		raw := []byte(val(m, "raw"))
		if !json.Valid(raw) || !decode(raw, &doc) || doc == nil {
			return nil
		}
		if m["cmd"] == "config" {
			return playback(object{"cmd": "config", "doc": doc})
		}
		next := obj(playback(object{"cmd": "read", "doc": doc, "remove": m["ids"]}))
		if m["cmd"] == "read" {
			return next
		}
		if len(next["items"].([]object)) == 0 {
			return object{"clear": true}
		}
		// 重新进入写入路径，保留旧版快照的去重和边界处理。
		return object{"snapshot": playback(object{"cmd": "write", "doc": normalizeSnapshot(next)})}
	case "save":
		out := object{}
		if m["snapshot"] != nil {
			out["snapshot"] = playback(object{"cmd": "write", "doc": m["snapshot"]})
		}
		if m["config"] != nil {
			out["config"] = playback(object{"cmd": "writeConfig", "doc": m["config"]})
		}
		return out
	}
	return nil
}

func normalizeSnapshot(next object) object {
	data, err := json.Marshal(next)
	if err != nil {
		panic(err)
	}
	var doc object
	if !decode(data, &doc) {
		panic("播放快照转换失败")
	}
	return doc
}
