package metadata

import (
	"encoding/json"
	"muses/mygo-client/internal/contract"
	"reflect"
	"strconv"
	"strings"
)

// 拒绝试听片段后只撤销队列对缓存和分片的引用，不删除磁盘上的文件。
// 下一次重试保留曲目、用户选择的音质和保存位置，从头请求音频。
func RejectedAudioChanges() map[string]any {
	return map[string]any{
		"localAudioPath": nil, "localAudioHash": nil, "localLyrics": nil,
		"resumeValidator": nil, "downloadedBytes": 0, "totalBytes": nil,
		"transferredBytes": 0, "transferTotalBytes": nil, "transferMessage": nil,
		"actualQualityLabel": nil, "qualityWarning": nil, "requestedQuality": nil,
		"warnings": []string{}, "skippedExisting": false,
	}
}

func taskFlow(m object) any {
	t := obj(m, "task")
	local := t["localAudioPath"] != nil
	dav := get(t, "target", "kind") == "WEBDAV"
	switch m["cmd"] {
	case "decline":
		t["status"], t["error"] = "PAUSED", "已取消下载：曲库中已存在这首歌"
	case "metadata":
		t["status"] = "METADATA"
	case "restore":
		t["requestedQuality"] = m["quality"]
		t["downloadedBytes"], t["totalBytes"], t["resumeValidator"] = m["bytes"], m["bytes"], nil
	case "reset":
		t["downloadedBytes"], t["totalBytes"], t["resumeValidator"] = 0, nil, nil
	case "downloading":
		t["requestedQuality"], t["status"] = m["quality"], "DOWNLOADING"
	case "savedBytes":
		t["transferredBytes"] = m["bytes"]
		if m["total"] != nil {
			t["transferTotalBytes"] = m["total"]
		}
	case "notice":
		t["transferMessage"] = nil
		if val(m, "message") != "" {
			t["transferMessage"] = m["message"]
		}
	case "rated":
		t["actualQualityLabel"], t["qualityWarning"], t["warnings"] = get(m, "report", "label"), get(m, "report", "warning"), m["warnings"]
	case "cached":
		t["localAudioPath"], t["localAudioHash"], t["warnings"], t["resumeValidator"] = m["path"], m["hash"], m["warnings"], nil
	case "begin":
		t["status"] = "PREPARING"
		t["transferredBytes"] = 0
		t["transferTotalBytes"] = nil
		t["error"], t["failureStage"], t["transferMessage"] = nil, nil, nil
		t["skippedExisting"] = false
		if !local {
			t["warnings"] = []string{}
			t["qualityWarning"], t["actualQualityLabel"] = nil, nil
		}
	case "recover":
		return reflect.DeepEqual(t["target"], m["target"]) && t["transferTotalBytes"] != nil && longValue(t["transferredBytes"]) >= longValue(m["total"])
	case "transfer":
		t["target"], t["transferTotalBytes"], t["warnings"] = m["target"], m["total"], m["warnings"]
		t["transferredBytes"] = 0
		t["transferMessage"] = nil
		t["status"] = "SAVING"
		if get(m, "target", "kind") == "WEBDAV" {
			t["status"] = "UPLOADING"
			t["transferMessage"] = "检查目标文件"
		}
	case "complete":
		t["status"] = "COMPLETED"
		t["savedLocation"] = m["location"]
		t["warnings"] = m["warnings"]
		t["transferredBytes"], t["skippedExisting"] = m["total"], m["skipped"]
		for _, key := range []string{"resumeValidator", "transferMessage", "localAudioPath", "localAudioHash", "localLyrics"} {
			t[key] = nil
		}
	case "cancel", "error", "rejectAudio":
		if t["status"] == "COMPLETED" {
			return t
		}
		if m["cmd"] == "rejectAudio" {
			for key, value := range RejectedAudioChanges() {
				t[key] = value
			}
			local = false
		}
		t["error"] = nil
		if m["cmd"] == "cancel" {
			t["status"] = "PAUSED"
		} else {
			t["failureStage"] = t["status"]
			t["status"] = "FAILED"
			t["error"] = m["message"]
		}
		if local && dav {
			t["status"] = "PENDING_UPLOAD"
		}
	case "message":
		switch m["kind"] {
		case "timeout":
			if m["stageName"] == "UPLOADING" {
				return "WebDAV 响应超时，尚未确认远端保存结果，请稍后重试"
			}
			return "连接超时，请重试"
		case "host":
			return "网络不可用，请检查连接后重试"
		case "tls":
			if m["stageName"] == "UPLOADING" {
				return "WebDAV 上传连接中断，尚未确认远端文件完整，请重试"
			}
			return "安全连接中断，请检查网络或代理后重试"
		case "io":
			return "网络或文件写入失败，请检查连接和保存权限"
		}
		return m["message"]
	}
	return t
}

func onlineSong(row object) object {
	if parseURI(val(row, "path")) == nil {
		return nil
	}
	n, _ := strconv.ParseInt(val(row, "durationMs"), 10, 64)
	row["durationSec"] = n / 1000
	row["sourceType"] = "ONLINE"
	return row
}
func savedSong(s object) object {
	if s["sourceType"] != "ONLINE" || parseURI(val(s, "path")) == nil {
		return nil
	}
	data := object{}
	for _, key := range []string{"id", "sourceId", "title", "path", "artist", "album", "coverUri", "durationMs"} {
		data[key] = s[key]
	}
	if longValue(data["durationMs"]) <= 0 {
		data["durationMs"] = longValue(s["durationSec"]) * 1000
	}
	return data
}
func historySong(recent object) object {
	r := obj(recent, "onlineTrack")
	if r == nil {
		return nil
	}
	r["title"], r["id"], r["coverUri"] = recent["title"], recent["songId"], recent["coverUri"]
	return onlineSong(r)
}
func listeningFlow(m object) any {
	song := obj(m, "song")
	switch m["cmd"] {
	case "save":
		return savedSong(song)
	case "read":
		return onlineSong(song)
	case "recent":
		parts := []string{}
		for _, k := range []string{"artist", "album"} {
			if str(song, k) != "" {
				parts = append(parts, val(song, k))
			}
		}
		row := object{"songId": song["id"], "title": song["title"], "subtitle": strings.Join(parts, " - "), "coverUri": song["coverUri"], "playedAt": m["now"]}
		if saved := savedSong(song); saved != nil {
			saved["durationMs"] = song["durationMs"]
			delete(saved, "title")
			delete(saved, "id")
			delete(saved, "coverUri")
			row["onlineTrack"] = saved
		}
		return row
	case "history":
		return historySong(song)
	case "restore":
		wanted := map[string]bool{}
		for _, id := range list(m, "queued") {
			wanted[val(id)] = true
		}
		out := []object{}
		add := func(s object) {
			if s != nil && wanted[val(s, "id")] {
				out = append(out, s)
				delete(wanted, val(s, "id"))
			}
		}
		for _, row := range list(m, "saved") {
			add(onlineSong(obj(row)))
		}
		for _, row := range list(m, "recent") {
			add(historySong(obj(row)))
		}
		return out
	}
	return nil
}

// 使用与宿主相同的参数契约，只允许返回下载任务的状态操作。任务来自锁内快照。
func ApplyDownloadExecution(binding string, arguments, raw json.RawMessage, embedded *string) (json.RawMessage, bool) {
	var args, task object
	if !decode(arguments, &args) || args == nil || !decode(raw, &task) || task == nil {
		return nil, false
	}
	cmd, ok := applyDownloadStep(binding, args, task)
	if !ok || cmd == "" {
		return nil, ok
	}
	if cmd == "cached" {
		task["localLyrics"] = embedded
	}
	next, err := json.Marshal(task)
	return next, err == nil
}

// 两种存储都在事务内验证当前阶段。空命令表示过期回调，不再改写任务。
func applyDownloadStep(binding string, args, task object) (string, bool) {
	if args == nil || task == nil {
		return "", false
	}
	if _, exists := args["task"]; exists {
		return "", false
	}
	args["task"] = task
	stage, m, ok := contract.Bind(binding, args, nil)
	if !ok || stage != "taskFlow" || m["cmd"] == "recover" || m["cmd"] == "message" {
		return "", false
	}
	status := contract.DownloadStatus(val(task, "status"))
	if status == "COMPLETED" || m["cmd"] != "begin" && !status.Active() {
		return "", true
	}
	if m["cmd"] == "savedBytes" && status != "SAVING" && status != "UPLOADING" {
		return "", true
	}
	taskFlow(m)
	return val(m, "cmd"), true
}
