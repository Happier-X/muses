package metadata

import (
	"encoding/json"
	"muses/mygo-client/internal/contract"
	"strconv"
	"strings"
)

// 旧快照允许数字和布尔值充当文本。回滚时必须保留原文的空白。
func scalar(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case json.Number:
		return x.String(), true
	case bool:
		return strconv.FormatBool(x), true
	}
	return "", false
}
func copyText(dst, src object, keys ...string) {
	for _, k := range keys {
		if s, ok := scalar(src[k]); ok {
			dst[k] = s
		}
	}
}
func enumWire(m object, k string, encode bool, values ...string) {
	s, _ := scalar(m[k])
	delete(m, k)
	for _, v := range values {
		name := strings.ToUpper(strings.ReplaceAll(v, "-", "_"))
		if encode && s == name {
			m[k] = v
			return
		}
		if !encode && s == v {
			m[k] = name
			return
		}
	}
}
func snapshot(v any, encode bool) object {
	src, _ := v.(object)
	title, ok := scalar(src["title"])
	if !ok {
		return nil
	}
	dst := object{"title": title}
	copyText(dst, src, "artist", "album", "coverUri", "lyrics", "lyricsFormat", "lyricsSource")
	enumWire(dst, "lyricsFormat", encode, "lrc", "ttml", "yrc", "qrc")
	enumWire(dst, "lyricsSource", encode, "embedded", "sidecar", "scrape", "online")
	if meta, ok := src["metaSources"].(object); ok {
		sources := object{}
		for _, k := range []string{"title", "artist", "album", "cover"} {
			sources[k] = meta[k]
			enumWire(sources, k, encode, "embedded", "manual", "scrape", "cloud")
		}
		if encode || len(sources) > 0 {
			dst["metaSources"] = sources
		}
	}
	return dst
}
func writebackRow(stage string, row object, encode bool) object {
	id, ok := scalar(row["songId"])
	if !ok {
		return nil
	}
	dst := object{"songId": id}
	switch stage {
	case "queue":
		dst["addedAt"], _ = scalar(row["addedAt"])
		return dst
	case "journal":
		before := snapshot(row["songBefore"], encode)
		if before == nil {
			return nil
		}
		dst["songBefore"] = before
		dst["createdAt"], _ = scalar(row["createdAt"])
		copyText(dst, row, "coverSnapshot")
		for _, k := range []string{"coverWritten", "fileSaved", "fileSnapshotKnown", "coverSnapshotRequired"} {
			v, exists := row[k]
			s, _ := scalar(v)
			dst[k] = s == "true" || (!exists && (k == "coverWritten" || k == "fileSaved"))
		}
		if _, exists := row["changedFields"]; !exists {
			return dst
		}
		// 未知的字段范围不能退化为允许全部回滚。
		if _, valid := row["changedFields"].([]any); !valid {
			return nil
		}
	case "history":
		copyText(dst, row, "id", "songArtist", "failureReason", "status")
		enumWire(dst, "status", encode, "success", "file-failed", "failed")
		if dst["status"] == nil || dst["id"] == nil {
			return nil
		}
		for _, k := range []string{"journalId", "songTitle", "at"} {
			dst[k], _ = scalar(row[k])
		}
	default:
		return nil
	}
	fields := []string{}
	for _, v := range list(row, "changedFields") {
		if s, ok := scalar(v); ok {
			fields = append(fields, s)
		} else if stage == "journal" && v == nil {
			fields = append(fields, "null")
		}
	}
	dst["changedFields"] = fields
	return dst
}

func writeback(data []byte, r request) any {
	var input struct {
		Document object
		Encode   bool
	}
	if !decode(data, &input) {
		return nil
	}
	root := input.Document
	key := ""
	for _, format := range contract.Snapshots {
		if format.Stage == r.Stage {
			key = format.Rows
			break
		}
	}
	if key == "" {
		return nil
	}
	rows := list(root, key)
	if rows == nil {
		return nil
	}
	version, _ := scalar(root["version"])
	n, err := strconv.ParseInt(version, 10, 32)
	if err != nil {
		n = 1
	}
	out := object{"version": n}
	if input.Encode {
		out["version"] = strconv.FormatInt(n, 10)
	}
	if r.Stage == "journal" {
		out["journalId"], _ = scalar(root["journalId"])
	}
	entries := make([]object, 0, len(rows))
	for _, v := range rows {
		row, _ := v.(object)
		if entry := writebackRow(r.Stage, row, input.Encode); entry != nil {
			entries = append(entries, entry)
		} else if input.Encode {
			return nil
		}
	}
	out[key] = entries
	return out
}
