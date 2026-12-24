package metadata

import (
	"slices"
	"unicode/utf16"
)

func mergeCandidate(m object) object {
	song, hit, prev := obj(m, "song"), obj(m, "hit"), obj(m, "previous")
	row := object{"songId": song["id"], "songTitle": song["title"], "currentLyrics": song["lyrics"], "currentCoverUri": song["coverUri"], "coverUrl": m["coverUrl"], "confidence": m["confidence"]}
	failed := []string{}
	for _, k := range fields {
		row["current"+upper(k)] = song[k]
		row["matched"+upper(k)] = hit[k]
	}
	if m["textFailed"] == true {
		failed = append(failed, "text")
		if prev != nil {
			for _, k := range []string{"matchedTitle", "matchedArtist", "matchedAlbum", "confidence"} {
				row[k] = prev[k]
			}
		}
	}
	if m["coverFailed"] == true {
		failed = append(failed, "cover")
		if prev != nil {
			row["coverUrl"] = prev["coverUrl"]
		}
	}
	row["failedRequests"] = failed
	for _, k := range []string{"editTitle", "editArtist", "editAlbum", "editLyrics"} {
		row[k] = prev[k]
	}
	allowed := batchAvailable(row)
	chosen := []any{}
	for _, k := range list(prev, "checkedFields") {
		if slices.Contains(allowed, k) {
			chosen = append(chosen, k)
		}
	}
	row["checkedFields"], row["checked"] = chosen, len(chosen) > 0
	return row
}

func historyPreview(m object) object {
	e := obj(m, "entry")
	before := obj(e, "songBefore")
	keys := list(e, "changedFields")
	if e["changedFields"] == nil {
		keys = []any{"title", "artist", "album", "lyrics", "cover"}
	}
	out := object{"token": m["token"], "date": e["createdAt"], "fileSnapshotKnown": e["fileSnapshotKnown"], "changedFields": keys, "blocker": nil}
	cover := slices.Contains(keys, any("cover"))
	switch {
	case e["fileSaved"] != true:
		out["blocker"] = "该条文件写入尚未确认"
	case m["hasRevision"] != true:
		out["blocker"] = "当前文件无法核对版本，暂不支持从历史恢复。"
	case cover && e["coverWritten"] == true && m["coverSize"] == nil:
		out["blocker"] = "没有可靠的主封面快照，暂不能完整恢复"
	}
	for k, v := range map[string]object{"current": obj(m, "current"), "before": before} {
		// 与 Kotlin String.length 一致，按 UTF-16 计数。
		units := utf16.Encode([]rune(val(v, "lyrics")))
		out[k] = object{"title": v["title"], "artist": v["artist"], "album": v["album"], "lyricsLength": len(units)}
		if k == "before" && slices.Contains(keys, any("lyrics")) {
			out["historicalLyrics"] = nil
			if v["lyrics"] != nil {
				out["historicalLyrics"] = string(utf16.Decode(units[:min(300, len(units))]))
			}
		}
	}
	if cover {
		out["coverWritten"], out["coverSize"] = e["coverWritten"], m["coverSize"]
	}
	return out
}
