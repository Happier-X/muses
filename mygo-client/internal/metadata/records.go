package metadata

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"muses/mygo-client/internal/contract"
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
func updateSong(s, c object, written bool) contract.Song {
	return ApplyWritten(as[contract.Song](s), as[contract.ScrapeChanges](c), written)
}

// ApplyWritten 只改动提交的标签。空封面表示清除，没有内嵌的封面仍保留刮削来源。
func ApplyWritten(s contract.Song, c contract.ScrapeChanges, written bool) contract.Song {
	var meta contract.MetaSources
	if s.MetaSources != nil {
		meta = *s.MetaSources
	}
	if c.Title != nil {
		s.Title = *c.Title
		meta.Title = new(contract.MetaFieldSourceEmbedded)
	}
	if c.Artist != nil {
		s.Artist = c.Artist
		meta.Artist = new(contract.MetaFieldSourceEmbedded)
	}
	if c.Album != nil {
		s.Album = c.Album
		meta.Album = new(contract.MetaFieldSourceEmbedded)
	}
	uri := c.CoverUri
	if uri == nil {
		uri = c.CoverRemoteUrl
	}
	if uri != nil {
		s.CoverUri = uri
		if *uri == "" {
			s.CoverUri = nil
		}
		meta.Cover = new(contract.MetaFieldSourceScrape)
		if written {
			meta.Cover = new(contract.MetaFieldSourceEmbedded)
		}
	}
	if c.Lyrics != nil {
		s.Lyrics = c.Lyrics
		s.LyricsSource = new(contract.LyricsSourceEmbedded)
	}
	if c.LyricsFormat != nil {
		s.LyricsFormat = c.LyricsFormat
	}
	if meta != (contract.MetaSources{}) {
		s.MetaSources = &meta
	}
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
		return historyRecords(m)
	case "queue":
		return queueRecords(m)
	}
	return nil
}
