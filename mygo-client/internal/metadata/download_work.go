package metadata

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// 大音频始终在临时目录中。宿主只负责平台标签、网络及持久化调用。
func downloadWork(m object) any {
	task := obj(m, "task")
	switch m["cmd"] {
	case "prepare":
		local := task["localAudioPath"] != nil
		out := object{"cached": local, "rate": !local || task["actualQualityLabel"] == nil, "warnings": []any{}}
		if local {
			out["warnings"] = task["warnings"]
		} else {
			out["ref"] = parseURI(val(task, "track", "reference"))
			if obj(out, "ref") == nil {
				out["error"] = "在线歌曲信息无效，请重新加入队列"
			}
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
	case "tag":
		track := obj(m, "track")
		return object{"title": track["title"], "artist": track["artist"], "album": track["album"], "lyrics": m["lyrics"]}
	case "cache":
		file := val(m, "file")
		f, e := os.OpenFile(file, os.O_RDWR, 0)
		if e != nil {
			return object{"error": "本地音频无法打开"}
		}
		e = f.Sync()
		closeErr := f.Close()
		if e != nil || closeErr != nil {
			return object{"error": "本地音频保存失败"}
		}
		result := obj(pendingAudio(object{"cmd": "digest", "file": file}))
		if result["hash"] == nil {
			return object{"error": "本地音频完整性核验失败"}
		}
		if m["written"] != true {
			result["warning"] = "歌曲信息内嵌失败，已跳过，可稍后刮削"
		}
		return result
	case "destination":
		target := m["target"]
		warning := downloadMeta(object{"cmd": "target", "previous": task["target"], "target": target, "changed": !reflect.DeepEqual(task["target"], target)})
		recover := taskFlow(object{"cmd": "recover", "task": task, "target": target, "total": m["total"]})
		return object{"upload": get(target, "kind") == "WEBDAV", "recover": recover, "warning": warning}
	case "saved":
		saved := obj(m, "saved")
		var song any
		if saved["skippedExisting"] != true {
			song = downloadMeta(object{"cmd": "library", "track": m["track"], "target": m["target"], "physical": saved["physicalPath"], "location": saved["location"], "lyrics": m["lyrics"]})
		}
		return object{"song": song, "warnings": saved["warnings"], "failure": "文件已保存，曲库同步失败，请重新扫描音源"}
	case "duration":
		if sessionPlan(object{"cmd": "duration", "actual": m["actual"], "expected": m["expected"]}) == true {
			return fmt.Sprintf("音源返回试听或截短片段（%d 秒，原曲 %d 秒），未保存，请更换音源后重试", longValue(m["actual"])/1000, longValue(m["expected"])/1000)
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
	case "probe":
		if m["quality"] == m["requested"] {
			return m["validator"]
		}
	case "transfer":
		row := obj(m, "row")
		upload := m["upload"] == true
		next := val(row, "Next")
		result := object{"progress": row["Ready"] == true, "notice": upload && val(row, "Message") != val(m, "previous")}
		switch {
		case !upload && row["Unavailable"] == true:
			result["unavailable"] = true
		case upload && row["Expired"] == true:
			result["expired"] = true
		case val(row, "Error") != "":
			result["error"] = row["Error"]
		case row["Done"] == true:
			result["done"] = true
		case next == "quality":
			name := val(row, "Probe")
			if !strings.HasPrefix(name, "quality-") || strings.ContainsAny(name, "/\\") {
				result["error"] = "无效的音质探测文件"
			}
		case next != "poll":
			result["error"] = "无效的传输状态"
		}
		return result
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
