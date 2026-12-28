package metadata

import (
	"crypto/sha256"
	"fmt"
	"muses/mygo-client/internal/contract"
	"slices"
	"strings"
)

// 状态随任务往返，取消任务不需要清理跨进程的全局状态。
type attemptState = contract.DownloadAttempt

func downloadAttempt(m object) any {
	state := as[attemptState](m["state"])
	state.Save, state.Reset, state.KeepError, state.Resume = false, false, false, false
	state.Candidates = nil
	state.PreferTruncated = state.Multi
	state.Next = "resolve"
	advance := false
	switch m["event"] {
	case "start":
		state = attemptState{Levels: routing(object{"cmd": "levels", "keys": m["keys"], "requested": m["requested"]}).([]string), Multi: m["multi"] == true, Count: 1, Next: "resolve"}
		if state.Multi {
			state.Count = -1
		}
	case "alternatives":
		state.Candidates = downloadCandidates(m)
		state.Count = 1 + int32(len(state.Candidates))
	case "url":
		state.Current = ""
		state.Actual = nil
		if url := val(m, "url"); url != "" {
			state.Current = fmt.Sprintf("%x", sha256.Sum256([]byte(url)))
		}
		if m["actual"] != nil {
			key := val(m, "actual")
			state.Actual = &key
		}
		if state.Multi && (state.Current != "" && slices.Contains(state.Fetched, state.Current) || m["actual"] != nil && m["actual"] != state.Levels[state.Level]) {
			advance = true
		} else {
			state.Next = "fetch"
			// 续传只认任务开始前的音质。换源或重试时不能复用第一次请求的分片。
			state.Reset = state.Started || state.Multi && (state.Index > 0 || state.Level > 0)
			if m["resumable"] == true {
				state.Resume = !state.Reset && str(m, "actual") != "" && m["actual"] == m["previous"]
				state.Reset = !state.Resume
			}
			state.Started = true
			return state
		}
	case "audio":
		if state.Current != "" {
			state.Fetched = append(state.Fetched, state.Current)
		}
		if !state.Multi {
			state.Next = "accept"
			return state
		}
		decision := routing(object{"cmd": "result", "selected": m["selected"], "key": state.Levels[state.Level], "actual": m["actual"], "fallback": get(m, "state", "Best"), "saved": state.HasBackup})
		switch decision {
		case "restore", "accept":
			state.Next = val(decision)
			return state
		case "save":
			state.HasBackup = true
			state.BackupIndex, state.BackupLevel, state.BackupExt = state.Index, state.Actual, val(m, "extension")
			state.Save = true
			state.Best = as[*contract.DownloadAudioQuality](m["actual"])
		}
		advance = true
	case "unavailable":
		// 多个平台可能返回同一失效链接。记录摘要，保留同档位的其他地址。
		if state.Multi && state.Current != "" {
			state.Fetched = append(state.Fetched, state.Current)
		}
		if routing(object{"cmd": "retry", "preview": m["truncated"], "canRetry": m["retry"], "attempt": get(m, "state", "Retry")}) == "repeat" {
			state.Retry++
			return state
		}
		if !state.Multi {
			state.Level = max(state.Level, int32(slices.Index(state.Levels, val(m, "actual"))))
		}
		advance = true
	case "timeout", "resolveError":
		state.KeepError = m["event"] == "resolveError" && !state.Multi && m["rejected"] == true
		if !state.Multi && (m["event"] == "timeout" || m["rejected"] != true) {
			state.Next = "throw"
			return state
		}
		advance = true
	default:
		return nil
	}
	if advance {
		state.Index++
		state.Retry = 0
	}
	if state.Count < 0 && state.Index > 0 {
		state.Next = "alternatives"
		return state
	}
	if state.Count >= 0 && state.Index >= state.Count {
		state.Index = 0
		state.Level++
	}
	if int(state.Level) >= len(state.Levels) {
		state.Next = "throw"
		state.Reason = "音源没有可用的下载档位"
		if state.Multi {
			state.Reason = "各平台均没有可用的下载档位"
		}
		if state.HasBackup {
			state.Next = "restore"
		}
	}
	return state
}

// 只返回可用平台的候选下标。保留提供方顺序，曲目正文不随每次尝试往返。
func downloadCandidates(m object) []int32 {
	platforms := map[string]bool{}
	for _, platform := range list(m, "platforms") {
		platforms[val(platform)] = true
	}
	type ref struct{ platform, info string }
	key := func(item any) ref { return ref{val(item, "platform"), val(item, "musicInfoJson")} }
	seen := map[ref]bool{key(m["original"]): true}
	var indices []int32
	for i, item := range list(m, "items") {
		k := key(item)
		if !seen[k] && platforms[k.platform] && strings.TrimSpace(k.platform) != "" && strings.TrimSpace(k.info) != "" {
			seen[k] = true
			indices = append(indices, int32(i))
		}
	}
	return indices
}

func downloadMeta(m object) any {
	track := obj(m, "track")
	switch m["cmd"] {
	case "library":
		t := obj(m, "target")
		if t["kind"] == "DEVICE" || t["sourceId"] == nil {
			return nil
		}
		path := m["physical"]
		if path == nil {
			path = m["location"]
		}
		typ := "LOCAL"
		if t["kind"] == "WEBDAV" {
			typ = "WEBDAV"
		}
		return object{"id": fmt.Sprintf("%x", sha256.Sum256([]byte(val(t, "sourceId")+"|"+val(path)))), "sourceId": t["sourceId"], "path": m["location"], "title": track["title"], "artist": track["artist"], "album": track["album"], "durationMs": track["durationMs"], "durationSec": longValue(track["durationMs"]) / 1000, "lyrics": m["lyrics"], "sourceType": typ}
	case "seed":
		ref := parseURI(val(track, "reference"))
		if ref != nil && ref["platform"] == get(m, "ref", "platform") && ref["musicInfoJson"] == get(m, "ref", "musicInfoJson") {
			return object{"lyrics": track["lyrics"], "cover": track["coverUri"]}
		}
		return object{}
	case "lyrics":
		lines := []string{}
		usable := false
		for _, v := range list(m, "lines") {
			ms := longValue(get(v, "timeMs"))
			if ms < 0 {
				continue
			}
			usable = usable || str(v, "text") != "" || str(v, "translation") != ""
			time := fmt.Sprintf("[%02d:%02d.%02d]", ms/60000, ms/1000%60, ms/10%100)
			lines = append(lines, time+val(v, "text"))
			if str(v, "translation") != "" {
				lines = append(lines, time+val(v, "translation"))
			}
		}
		if !usable {
			return object{"match": true}
		}
		return object{"lyrics": strings.Join(lines, "\n"), "match": m["timed"] != true}
	case "target":
		if m["previous"] == nil || m["changed"] != true {
			return nil
		}
		return "原保存位置「" + val(m, "previous", "label") + "」已不存在，本次保存到「" + val(m, "target", "label") + "」"
	case "upload":
		if get(m, "server", "type") != "WEBDAV" || get(m, "server", "url") != m["original"] || dav(object{"cmd": "sameServer", "server": m["original"], "url": m["url"]}) != true {
			return "WebDAV 音源已变更，请核对原上传目标；本地文件已保留"
		}
		return ""
	}
	return nil
}
