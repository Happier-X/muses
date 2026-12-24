package metadata

import (
	"reflect"
	"slices"
	"strings"
)

func beforeTags(song, tags object) object {
	before := object{}
	for _, k := range []string{"title", "artist", "album", "coverUri", "lyrics", "lyricsFormat", "lyricsSource", "metaSources"} {
		before[k] = song[k]
	}
	if tags != nil {
		before["title"] = val(tags, "title")
		for _, k := range []string{"artist", "album", "lyrics"} {
			before[k] = tags[k]
		}
	}
	return before
}
func touchesCover(entry object) bool {
	return entry["coverWritten"] == true && (entry["changedFields"] == nil || slices.Contains(list(entry, "changedFields"), any("cover")))
}
func writeFailure(id any, code, message string) object {
	return object{"songId": id, "status": "FAILED", "fileResult": object{"ok": false, "code": code, "message": message}, "libraryUpdated": false, "error": message}
}
func writePlan(m object) any {
	id, song, entry := m["id"], obj(m, "song"), obj(m, "entry")
	switch m["cmd"] {
	case "snapshot":
		return beforeTags(song, obj(m, "tags"))
	case "check":
		if m["failed"] == true {
			return writeFailure(id, "song_read_failed", "读取歌曲信息失败，请稍后重试")
		}
		if song == nil {
			return writeFailure(id, "song_missing", "歌曲已不在曲库中，请返回队列刷新")
		}
		if m["expected"] != nil {
			old := obj(m, "original")
			if song["path"] != old["path"] || song["sourceId"] != old["sourceId"] || song["sourceType"] != old["sourceType"] || !reflect.DeepEqual(beforeTags(song, nil), beforeTags(old, nil)) || m["expected"] != m["revision"] {
				return writeFailure(id, "review_changed", "审核期间歌曲信息或音频文件已变化，已停止保存，请重新读取后再审核。")
			}
		}
		return nil
	case "cover":
		uri, remote := val(m, "uri"), val(m, "remote")
		if remote == "" {
			remote = uri
		}
		network := strings.HasPrefix(remote, "http://") || strings.HasPrefix(remote, "https://")
		return object{"requested": m["uri"] != "" && (m["uri"] != nil || m["remote"] != nil), "location": remote, "network": network, "local": !network && (strings.HasPrefix(remote, "file:") || m["remote"] != nil || m["file"] == true)}
	case "result":
		if m["exception"] != nil {
			return writeFailure(id, "unknown", val(m, "exception"))
		}
		file := obj(m, "file")
		ok := file["ok"] == true
		result := object{"songId": id, "fileResult": file, "libraryUpdated": m["updated"] == true, "coverSkipped": ok && m["written"] != true}
		switch {
		case !ok:
			result["status"] = "FILE_FAILED"
		case m["updated"] != true:
			result["status"] = "FAILED"
			result["error"] = "文件标签已保存，但曲库更新失败，请重试"
		default:
			result["status"] = "SUCCESS"
		}
		return result
	case "journal":
		// 中断时保留未确认项，常规结束只保留已写入的文件。
		cancelled := m["cancelled"] == true
		confirmed := map[string]bool{}
		rollback := !cancelled
		for _, row := range list(m, "results") {
			if get(row, "fileResult", "ok") == true {
				confirmed[val(row, "songId")] = true
				rollback = false
				continue
			}
			switch get(row, "fileResult", "code") {
			case "review_changed", "file_changed", "review_check_unsupported", "song_missing", "song_read_failed":
			default:
				rollback = false
			}
		}
		if rollback {
			return nil
		}
		rows := []object{}
		for i, k := range list(m, "keys") {
			written, ok := obj(m, "covers")[val(k)]
			if !ok {
				written = true
			}
			if confirmed[val(k)] || cancelled && ok {
				rows = append(rows, object{"index": i, "written": written})
			} else if cancelled {
				rows = append(rows, object{"index": i})
			}
		}
		return rows
	case "revert":
		if entry["fileSaved"] != true || touchesCover(entry) && entry["coverSnapshotRequired"] == true && entry["coverSnapshot"] == nil {
			return nil
		}
		plan := restoreSong(m)
		if touchesCover(entry) {
			plan["key"] = entry["coverSnapshot"]
		}
		return plan
	case "history":
		if entry["fileSaved"] != true || m["same"] != true {
			return object{"error": "历史记录已变化，请重新预览"}
		}
		if m["current"] != true || m["expected"] == nil || m["revision"] != m["expected"] {
			return object{"error": "歌曲或文件已变化，或无法核对版本，请重新预览"}
		}
		if touchesCover(entry) && entry["coverSnapshot"] == nil {
			return object{"error": "该版本没有可靠的主封面快照，无法完整恢复本次字段"}
		}
		if audit := obj(m, "audit"); audit != nil && (audit["fileSnapshotKnown"] != true || touchesCover(entry) && audit["coverSnapshot"] == nil) {
			return object{"error": "无法保存恢复前的标签或主封面快照，已停止恢复"}
		}
		if touchesCover(entry) {
			return object{"key": val(entry, "coverSnapshot")}
		}
		return object{"key": ""}
	}
	return nil
}
