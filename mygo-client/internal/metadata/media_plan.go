package metadata

import (
	"fmt"
	"strings"
)

func mediaPlan(m object) any {
	switch m["cmd"] {
	case "buttons":
		liked := get(m, "state", "current") == true
		label := val(m, "state", "label")
		if m["state"] == nil {
			label = "标记我喜欢"
		}
		lyrics := "开启桌面歌词"
		if m["enabled"] == true {
			lyrics = "关闭桌面歌词"
		}
		return []object{{"label": label, "selected": liked, "enabled": m["state"] != nil}, {"label": lyrics, "selected": m["enabled"] == true, "enabled": true}}
	case "toggle":
		if m["lyrics"] == true {
			if m["enabled"] != true && m["permission"] != true {
				return object{"cmd": "permission", "message": "请先在设置中允许悬浮窗权限，再开启桌面歌词"}
			}
			return object{"cmd": "lyrics", "value": m["enabled"] != true}
		}
		if m["same"] != true || m["state"] == nil {
			return object{"cmd": "invalid"}
		}
		if get(m, "state", "fixed") == true {
			return object{"cmd": "fixed", "message": "曲库歌曲固定为我喜欢"}
		}
		return object{"cmd": "commit"}
	case "metadata":
		out := object{}
		parts := []string{}
		for _, key := range []string{"title", "artist"} {
			for _, src := range []string{"library", "online", "item"} {
				if v := get(m, src, key); v != nil {
					out[key] = v
					if str(v) != "" {
						parts = append(parts, str(v))
					}
					break
				}
			}
		}
		out["label"] = strings.Join(parts, " - ")
		return out
	case "snapshot":
		items := []object{}
		for _, id := range list(m, "queue") {
			items = append(items, object{"songId": id})
		}
		return object{"items": items, "originalOrder": items, "currentSongId": m["current"], "positionMs": max(int64(0), longValue(m["position"])), "currentIndex": m["index"]}
	case "restore":
		local := map[string]bool{}
		for _, id := range list(m, "local") {
			local[val(id)] = true
		}
		online := map[string]bool{}
		for _, id := range list(m, "online") {
			online[val(id)] = true
		}
		ids := []string{}
		for _, v := range list(m, "queue") {
			if id := val(v); local[id] || online[id] {
				ids = append(ids, id)
			}
		}
		return ids
	case "failure":
		field := func(k, def string) string {
			if m[k] == nil {
				return def
			}
			return val(m, k)
		}
		source := field("sourceType", "UNKNOWN")
		out := object{"detail": fmt.Sprintf("播放失败：%s（code=%s, source=%s, http=%s） 歌曲=%s 请求平台=%s 脚本音源=%s 服务器=%s", val(m, "message"), val(m, "code"), source, field("http", "无"), field("name", "未知"), field("platform", "无"), field("script", "无"), field("host", "未知"))}
		if integer(m["http"]) == 429 {
			out["warning"] = "触发限流 429（source=" + source + "）"
		}
		return out
	}
	return nil
}

// 高频轮询只跨 JNI 传递时间和状态，不序列化歌词。
func LyricPoll(now, read, cover int64, changed, precise bool) int {
	bits := 0
	if changed {
		bits |= 1
	}
	if changed || now-cover >= 2000 {
		bits |= 2
	}
	if !precise && (changed || now-read >= 2000) {
		bits |= 4
	}
	return bits
}
func OverlayPosition(x, y, w, h, screenW, screenH int) int64 {
	x = min(max(0, x), max(0, screenW-w))
	y = min(max(0, y), max(0, screenH-h))
	return int64(x)<<32 | int64(y)
}

// 通知轮询只读取标志，不让播放器在每个时钟周期重新传递歌词。
// 位 1 清理旧会话，位 2 重读，位 4 采用页面已加载的在线文档。
func NotificationPoll(now, last int64, changed, hasSong, installed, online, fresh bool) int {
	flags := 0
	if changed {
		flags = 1
	}
	if !hasSong {
		return flags
	}
	if changed || !installed && now-last >= 2000 {
		flags |= 2
	}
	if online && fresh {
		flags |= 4
	}
	return flags
}

func ReassertLine(now, last int64, changed, overwritten bool) bool {
	return changed || overwritten && now-last >= 1000
}

// 位 1 读取曲库原文，位 2 启动在线请求。已有在线文档优先于缓存原文。
func DesktopSource(online, document, precise, loading bool) int {
	if !online {
		return 1
	}
	flags := 0
	if !document {
		flags = 1
	}
	if !loading && !precise {
		flags |= 2
	}
	return flags
}
