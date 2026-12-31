package metadata

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	"muses/mygo-client/internal/contract"
	"muses/mygo-client/internal/lyric"
)

// 状态随任务往返，取消任务不需要清理跨进程的全局状态。
type attemptState = contract.DownloadAttempt

func downloadAttempt(m object) any {
	state := as[attemptState](m["state"])
	state.Save, state.Reset, state.KeepError, state.Resume = false, false, false, false
	state.RejectUrl = false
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
		state.RejectUrl = state.Multi || m["truncated"] == true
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

// 脚本原文与匹配结果共用写入格式。保留空时间行，但只有有效逐字正文才跳过在线匹配。
type downloadLyrics struct {
	text          strings.Builder
	usable, timed bool
}

func (d *downloadLyrics) add(ms int64, text, translation string, timed bool) {
	if ms < 0 {
		return
	}
	body := strings.TrimSpace(text) != ""
	translated := strings.TrimSpace(translation) != ""
	d.usable = d.usable || body || translated
	d.timed = d.timed || timed && body
	if d.text.Len() > 0 {
		d.text.WriteByte('\n')
	}
	stamp := fmt.Sprintf("[%02d:%02d.%02d]", ms/60000, ms/1000%60, ms/10%100)
	d.text.WriteString(stamp)
	d.text.WriteString(text)
	if translated {
		d.text.WriteByte('\n')
		d.text.WriteString(stamp)
		d.text.WriteString(translation)
	}
}
func (d *downloadLyrics) result() object {
	if !d.usable {
		return object{"match": true}
	}
	return object{"lyrics": d.text.String(), "match": !d.timed}
}

// DownloadSong 使用实际文件路径生成稳定编号，播放地址仍使用存储层返回的位置。
func DownloadSong(track contract.DownloadTrack, target contract.DownloadTarget, saved contract.SavedDownload, lyrics *string) *contract.Song {
	if saved.SkippedExisting || target.Kind == "DEVICE" || target.Kind == "" || target.SourceId == nil {
		return nil
	}
	path := saved.Location
	if saved.PhysicalPath != nil {
		path = *saved.PhysicalPath
	}
	kind := contract.SourceType("LOCAL")
	if target.Kind == "WEBDAV" {
		kind = "WEBDAV"
	}
	return &contract.Song{
		Id: fmt.Sprintf("%x", sha256.Sum256([]byte(*target.SourceId+"|"+path))), SourceId: *target.SourceId, SourceType: kind,
		Path: saved.Location, Title: track.Title, Artist: track.Artist, Album: track.Album,
		DurationMs: track.DurationMs, DurationSec: track.DurationMs / 1000, Lyrics: lyrics,
	}
}

func downloadMeta(m object) any {
	track := obj(m, "track")
	switch m["cmd"] {
	case "script":
		raw := obj(m, "raw")
		var d downloadLyrics
		for _, line := range lyric.ParseLX(val(raw, "lyric"), val(raw, "tlyric"), val(raw, "rlyric"), val(raw, "lxlyric")) {
			d.add(line.MS, line.Text, line.Translation, len(line.Syllables) > 0)
		}
		return d.result()
	case "lyrics":
		var d downloadLyrics
		for _, line := range list(m, "lines") {
			d.add(longValue(get(line, "timeMs")), val(line, "text"), val(line, "translation"), m["timed"] == true)
		}
		return d.result()
	case "finish":
		lyrics := get(downloadMeta(object{"cmd": "lyrics", "lines": m["lines"]}), "lyrics")
		if lyrics == nil {
			lyrics = m["script"]
		}
		var cover any
		ref := parseURI(val(track, "reference"))
		if ref != nil && ref["platform"] == get(m, "ref", "platform") && ref["musicInfoJson"] == get(m, "ref", "musicInfoJson") {
			if lyrics == nil {
				lyrics = track["lyrics"]
			}
			cover = track["coverUri"]
		}
		art := downloadControl(object{"cmd": "art", "original": cover, "resolved": m["resolved"]})
		tags := object{"title": track["title"], "artist": track["artist"], "album": track["album"], "lyrics": lyrics}
		return object{"tags": tags, "art": art, "hasLyrics": strings.TrimSpace(val(lyrics)) != ""}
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
