package metadata

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"muses/mygo-client/internal/contract"
)

// 大音频始终在临时目录中。宿主只负责平台标签、网络及持久化调用。
func downloadWork(m object) any {
	switch m["cmd"] {
	case "prepare":
		task := obj(m, "task")
		track := obj(task, "track")
		local := task["localAudioPath"] != nil
		expected := longValue(track["durationMs"])
		var ref object
		if !local || expected <= 0 {
			ref = parseURI(val(track, "reference"))
		}
		if expected <= 0 {
			expected, _ = audioFlow(object{"cmd": "duration", "info": ref["musicInfoJson"]}).(int64)
		}
		out := object{"cached": local, "rate": !local || task["actualQualityLabel"] == nil, "warnings": []any{}}
		out["expectedMs"] = expected
		if local {
			if task["warnings"] != nil {
				out["warnings"] = task["warnings"]
			}
		} else if ref == nil {
			out["error"] = "在线歌曲信息无效，请重新加入队列"
		} else {
			key := val(task, "quality")
			if !slices.ContainsFunc(contract.Qualities, func(q contract.Quality) bool { return q.Key == key }) {
				key = contract.DefaultQuality
			}
			out["ref"] = ref
			out["baseName"] = fileBase(val(track, "artist"), val(track, "title"))
			out["attempt"] = downloadAttempt(object{"event": "start", "multi": m["multi"], "requested": key})
		}
		return out
	case "verify":
		file := val(m, "file")
		info, e := os.Stat(file)
		export := m["directory"] == nil
		valid := e == nil && info.Mode().IsRegular()
		if valid && !export {
			actual, ea := filepath.EvalSymlinks(file)
			root, er := filepath.EvalSymlinks(val(m, "directory"))
			valid = info.Size() > 0 && ea == nil && er == nil && filepath.Dir(actual) == root
		}
		var hash any
		if valid {
			hash = get(pendingAudio(object{"cmd": "digest", "file": file}), "hash")
		}
		return downloadControl(object{"cmd": "integrity", "valid": valid, "expected": m["expected"], "hash": hash, "export": export})
	case "destination":
		task := object{"target": m["preferred"], "transferredBytes": m["transferredBytes"], "transferTotalBytes": m["transferTotalBytes"]}
		target := destination(object{"cmd": "effective", "preferred": task["target"], "configured": m["configured"], "sources": m["sources"]})
		if get(target, "kind") == nil {
			target = object{"kind": "DEVICE", "label": "设备下载目录"}
		}
		warning := downloadMeta(object{"cmd": "target", "previous": task["target"], "target": target, "changed": !reflect.DeepEqual(task["target"], target)})
		recover := taskFlow(object{"cmd": "recover", "task": task, "target": target, "total": m["total"]})
		return object{"target": target, "upload": get(target, "kind") == "WEBDAV", "recover": recover, "warning": warning}
	case "saved":
		return DownloadSong(as[contract.DownloadTrack](m["track"]), as[contract.DownloadTarget](m["target"]), as[contract.SavedDownload](m["saved"]), as[*string](m["lyrics"]))
	case "duration":
		if message := DownloadDurationFailure(longValue(m["actual"]), longValue(m["expected"]), val(m, "reference")); message != "" {
			return message
		}
	case "failure":
		kind := val(m, "kind")
		if m["commit"] == true {
			kind = "commit"
		}
		causes := list(m, "causes")
		messages := []any{}
		for i, v := range causes {
			row := obj(v)
			if row == nil {
				continue
			}
			row["sensitive"] = true
			if row["message"] != nil {
				messages = append(messages, row["message"])
			}
			for _, class := range list(row, "classes") {
				code := exceptionKind(val(class))
				if code == "timeout" || code == "tls" {
					row["sensitive"] = false
				}
				if i == 0 && kind == "" {
					kind = code
				}
			}
			if row["sensitive"] == false {
				row["detail"] = row["message"]
			}
		}
		var message any
		switch kind {
		case "commit":
			message = val(at(m, 0, "causes"), "message")
		case "timeout", "host", "tls", "io":
			message = taskFlow(object{"cmd": "message", "stageName": m["phase"], "kind": kind})
		default:
			message = routing(object{"cmd": "failure", "type": m["type"], "messages": messages})
		}
		return object{"message": message, "detail": downloadControl(object{"cmd": "diagnostic", "phase": m["phase"], "message": message, "causes": causes})}

	}
	return nil
}

func exceptionKind(class string) string {
	switch class {
	case "java.net.SocketTimeoutException":
		return "timeout"
	case "java.net.UnknownHostException":
		return "host"
	case "javax.net.ssl.SSLException":
		return "tls"
	case "java.io.IOException":
		return "io"
	}
	return ""
}
