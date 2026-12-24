package metadata

import (
	"math/rand/v2"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

func recordTime(v any) string {
	n, _ := strconv.ParseInt(val(v), 10, 64)
	return time.UnixMilli(n).UTC().Format("2006-01-02T15:04:05.000Z")
}
func failureMessage(code, message, problem any) any {
	switch code {
	case "no_password", "missingCredentials":
		return "WebDAV 密码缺失，请到音源设置补全后重试"
	case "missingUrl":
		return "WebDAV 地址缺失，请到音源设置补全后重试"
	case "download_failed":
		if message == nil {
			return "下载 WebDAV 音频失败，请检查网络后重试"
		}
	}
	if message != nil {
		return message
	}
	if problem != nil {
		return problem
	}
	return "写回失败"
}
func changed(c object, order []string) []any {
	out := []any{}
	for _, k := range order {
		if c[k] != nil || k == "cover" && (c["coverUri"] != nil || c["coverRemoteUrl"] != nil) || k == "lyrics" && c["lyricsFormat"] != nil {
			out = append(out, k)
		}
	}
	return out
}
func setMeta(s, meta object) {
	s["metaSources"] = nil
	for _, k := range []string{"title", "artist", "album", "cover"} {
		if meta[k] != nil {
			s["metaSources"] = meta
			break
		}
	}
}
func updateSong(s, c object, written bool) object {
	meta := obj(s, "metaSources")
	if meta == nil {
		meta = object{}
	}
	for _, k := range fields {
		if c[k] != nil {
			s[k] = c[k]
			meta[k] = "EMBEDDED"
		}
	}
	uri := c["coverUri"]
	if uri == nil {
		uri = c["coverRemoteUrl"]
	}
	if uri != nil {
		if uri == "" {
			uri = nil
		}
		s["coverUri"] = uri
		meta["cover"] = "SCRAPE"
		if written {
			meta["cover"] = "EMBEDDED"
		}
	}
	if c["lyrics"] != nil {
		s["lyrics"] = c["lyrics"]
		s["lyricsSource"] = "EMBEDDED"
	}
	if c["lyricsFormat"] != nil {
		s["lyricsFormat"] = c["lyricsFormat"]
	}
	setMeta(s, meta)
	return s
}
func restoreSong(m object) object {
	s, e := obj(m, "song"), obj(m, "entry")
	before := obj(e, "songBefore")
	meta := obj(s, "metaSources")
	if meta == nil {
		meta = object{}
	}
	patch := object{}
	for _, k := range batchKeys {
		if e["changedFields"] != nil && !slices.Contains(list(e, "changedFields"), any(k)) {
			continue
		}
		if k != "lyrics" {
			meta[k] = get(before, "metaSources", k)
		}
		if k == "cover" {
			s["coverUri"] = before["coverUri"]
			if e["coverWritten"] != true {
				continue
			}
			switch snap := e["coverSnapshot"]; snap {
			case nil:
				uri := val(before, "coverUri")
				patch["coverUri"] = uri
				if strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://") {
					patch["coverRemoteUrl"] = uri
				}
			case "":
				patch["coverUri"] = ""
			default:
				patch["coverUri"] = "snapshot:" + val(snap)
				s["coverUri"] = m["location"]
			}
			continue
		}
		s[k] = before[k]
		patch[k] = val(before, k)
		if k == "lyrics" {
			s["lyricsFormat"] = before["lyricsFormat"]
			s["lyricsSource"] = before["lyricsSource"]
			patch["lyricsFormat"] = before["lyricsFormat"]
		}
	}
	if e["changedFields"] == nil {
		s["metaSources"] = before["metaSources"]
	} else {
		setMeta(s, meta)
	}
	return object{"song": s, "changes": patch}
}
func records(m object) any {
	switch m["cmd"] {
	case "utc":
		return recordTime(m["timestamp"])
	case "fields":
		return changed(obj(m, "changes"), []string{"title", "artist", "album", "lyrics", "cover"})
	case "update":
		return updateSong(obj(m, "song"), obj(m, "changes"), m["written"] == true)
	case "restore":
		return restoreSong(m)
	case "category":
		switch m["code"] {
		case "no_password", "missingCredentials":
			return "AUTH"
		case "download_failed":
			return "NETWORK"
		case "put_failed":
			return "UPLOAD"
		}
		return "OTHER"
	case "failure":
		return failureMessage(m["code"], m["message"], m["problem"])
	case "log":
		out := []object{}
		for _, r := range list(m, "results") {
			id := val(r, "songId")
			song := obj(m, "songs", id)
			title := song["title"]
			if title == nil {
				title = id
			}
			row := object{"id": "history-" + val(m, "timestamp") + "-" + id, "at": recordTime(m["timestamp"]), "journalId": m["journalId"], "songId": id, "songTitle": title, "songArtist": song["artist"], "status": get(r, "status"), "changedFields": changed(obj(m, "changes", id), []string{"cover", "lyrics", "title", "artist", "album"})}
			if get(r, "status") != "SUCCESS" {
				f := obj(r, "fileResult")
				if f["ok"] == true {
					f = nil
				}
				row["failureReason"] = failureMessage(f["code"], f["message"], get(r, "error"))
			}
			out = append(out, row)
		}
		return out
	case "history":
		rows := list(m, "items")
		now := val(m, "at")
		for i, x := range list(m, "append") {
			row := obj(x)
			row["id"] = "hist-" + now + "-" + strconv.Itoa(i) + "-" + strconv.FormatUint(uint64(rand.Uint32()>>1), 36)
			row["at"] = now
			rows = append(rows, row)
		}
		sort.SliceStable(rows, func(i, j int) bool { return val(rows[i], "at") > val(rows[j], "at") })
		if limit := integer(m["limit"]); limit > 0 && limit < len(rows) {
			rows = rows[:limit]
		}
		return rows
	case "queue":
		ids := list(m, "keys")
		set := map[string]bool{}
		for _, x := range ids {
			set[val(x)] = true
		}
		rows := []object{}
		positions := map[string]int{}
		op := m["operation"]
		count := 0
		for _, v := range list(m, "items") {
			key := val(v, "songId")
			if op == "remove" && set[key] || op == "keep" && !set[key] || op == "clear" {
				count++
				continue
			}
			if i, ok := positions[key]; ok && op == "add" {
				rows[i] = obj(v)
				continue
			}
			positions[key] = len(rows)
			rows = append(rows, obj(v))
		}
		if op == "add" {
			for _, v := range ids {
				id := val(v)
				if id == "" {
					continue
				}
				row := object{"songId": id, "addedAt": m["at"]}
				if i, ok := positions[id]; ok {
					rows[i] = row
				} else {
					count++
					positions[id] = len(rows)
					rows = append(rows, row)
				}
			}
		}
		return object{"items": rows, "count": count}
	}
	return nil
}
