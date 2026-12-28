package metadata

import (
	"muses/mygo-client/internal/contract"
	"regexp"
	"strings"
)

var addressInError = regexp.MustCompile("(?i)https?://[^[:space:]]+")

func downloadControl(m object) any {
	switch m["cmd"] {
	case "scheduleAdd":
		pending := []string{}
		seen := map[string]bool{"": true, val(m, "starting"): true}
		for _, key := range []string{"pending", "requested"} {
			for _, raw := range list(m, key) {
				id := val(raw)
				if !seen[id] {
					pending = append(pending, id)
					seen[id] = true
				}
			}
		}
		return object{"pending": pending, "launch": len(pending) > 0 && m["running"] != true}
	case "schedulePause":
		keep := []string{}
		for _, v := range list(m, "pending") {
			if m["id"] != nil && m["id"] != v {
				keep = append(keep, val(v))
			}
		}
		return object{"pending": keep, "cancel": m["id"] == nil || m["active"] == m["id"]}
	case "scheduleNext":
		// 依照提交顺序选择任务，同时跳过已移除、正在运行和已完成的记录。
		positions := map[string]int{}
		for i, id := range list(m, "ids") {
			status := contract.DownloadStatus(val(at(m, i, "statuses")))
			if !status.Active() && status != "COMPLETED" {
				positions[val(id)] = i
			}
		}
		pending := list(m, "pending")
		for i, id := range pending {
			if index, ok := positions[val(id)]; ok {
				return object{"index": index, "pending": pending[i+1:]}
			}
		}
		return object{"pending": []string{}, "stop": m["uploading"] != true}
	case "snapshot":
		return object{"scheduledTaskIds": m["scheduled"], "scheduledScrapeIds": m["retrying"], "scrapeUploading": m["active"], "scrapeUploads": m["uploads"]}
	case "missing":
		status := integer(m["status"])
		return status == 404 || status == 410
	case "metadataPolicy":
		return object{"script": 12000, "match": 20000, "cover": 8000, "limit": 8 << 20}
	case "art":
		url := val(m, "resolved")
		if strings.TrimSpace(url) == "" {
			url = val(m, "original")
		}
		if strings.TrimSpace(url) == "" {
			return object{"local": false}
		}
		return object{"url": url, "local": strings.HasPrefix(url, "file://")}
	case "warnings":
		messages := []string{}
		if m["failed"] == true {
			messages = append(messages, "歌词获取失败")
		}
		if str(m, "lyrics") == "" {
			messages = append(messages, "未找到歌词")
		}
		if m["cover"] != true {
			messages = append(messages, "未获取到封面")
		}
		return messages
	case "retry":
		seen := map[string]bool{}
		for _, id := range list(m, "scheduled") {
			seen[val(id)] = true
		}
		ids := []string{}
		for _, id := range list(m, "requested") {
			if !seen[val(id)] {
				ids = append(ids, val(id))
				seen[val(id)] = true
			}
		}
		return ids
	case "saved":
		path := val(m, "location")
		if path == "" {
			return -3
		}
		if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
			return -2
		}
		for i, v := range list(m, "servers") {
			if get(v, "type") != "WEBDAV" || m["id"] != nil && m["id"] != get(v, "id") {
				continue
			}
			base := strings.TrimRight(val(v, "url"), "/")
			if base != "" && strings.HasPrefix(path, base+"/") && dav(object{"cmd": "sameServer", "url": path, "server": base}) == true {
				return i
			}
		}
		return -1
	case "commit":
		return PlanDownloadCommit(as[[]contract.QueueRow](m["queue"]), val(m, "id"), as[*string](m["previous"]))
	case "export":
		switch {
		case m["found"] != true:
			return "下载任务不存在"
		case m["busy"] == true || m["scheduled"] == true:
			return "请先暂停任务"
		case m["path"] == nil:
			return "没有待上传音频"
		}
	case "integrity":
		if m["valid"] != true {
			return "已保存的本地音频不存在，请检查本地文件"
		}
		if m["hash"] == nil || m["expected"] != m["hash"] {
			if m["export"] == true {
				return "本地音频完整性核验失败"
			}
			return "本地音频完整性核验失败，已停止上传"
		}
	case "upload":
		source := obj(m, "server")
		if source == nil {
			return object{"error": "保存位置的 WebDAV 音源已被删除，请重新选择保存位置"}
		}
		if source["type"] != "WEBDAV" {
			return object{"error": "保存目标不是 WebDAV 音源"}
		}
		folder := davTarget(object{"server": source["url"], "path": m["path"], "directory": true})
		if folder == nil {
			return object{"error": "保存目录无效"}
		}
		return object{"directory": folder}
	case "diagnostic":
		lines := []string{}
		for _, v := range list(m, "causes") {
			line := val(v, "type")
			if msg := val(v, "detail"); strings.TrimSpace(msg) != "" {
				line += ": " + addressInError.ReplaceAllString(msg, "[地址已隐藏]")
			}
			lines = append(lines, line)
			for _, frame := range list(v, "frames") {
				lines = append(lines, "    at "+val(frame))
			}
		}
		return "阶段=" + val(m, "phase") + "；" + val(m, "message") + "\n" + strings.Join(lines, "\n")
	}
	return nil
}

// 两端共用按歌曲去重和按原任务编号替换的规则。负一表示追加，空索引表示拒绝。
func PlanDownloadCommit(rows []contract.QueueRow, track string, previous *string) contract.DownloadCommit {
	for i, row := range rows {
		if row.Track.Id != track {
			continue
		}
		if previous == nil {
			return contract.DownloadCommit{Message: "歌曲已在下载队列中"}
		}
		if row.Id != *previous || row.Status != "COMPLETED" {
			return contract.DownloadCommit{Message: "下载队列已变更，请重试"}
		}
		return contract.DownloadCommit{Message: "已添加到下载队列", Index: new(int32(i))}
	}
	if previous != nil {
		return contract.DownloadCommit{Message: "下载队列已变更，请重试"}
	}
	return contract.DownloadCommit{Message: "已添加到下载队列", Index: new(int32(-1))}
}
