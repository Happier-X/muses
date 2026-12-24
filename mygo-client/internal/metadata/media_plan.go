package metadata

import (
	"fmt"
	"math"
	"muses/mygo-client/internal/contract"
	"strings"
)

func mediaPlan(m object) any {
	switch m["cmd"] {
	case "order":
		indices := map[string]int{}
		i := 0
		for _, key := range []string{"online", "local", "saved"} {
			for _, id := range list(m, key) {
				if _, ok := indices[val(id)]; !ok {
					indices[val(id)] = i
				}
				i++
			}
		}
		rows := []int{}
		for _, id := range list(m, "ordered") {
			if n, ok := indices[val(id)]; ok {
				rows = append(rows, n)
			}
		}
		return rows
	case "timeline":
		m["cmd"] = "restore"
		ids := mediaPlan(m).([]string)
		start := obj(sessionPlan(object{"cmd": "queue", "items": ids, "id": m["current"], "position": m["position"], "restore": true}))
		start["ids"] = ids
		return start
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
		return []object{{"command": "favorite", "label": label, "selected": liked, "enabled": m["state"] != nil}, {"command": "lyrics", "label": lyrics, "selected": m["enabled"] == true, "enabled": true}}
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
		unique := []string{}
		seen := map[string]bool{}
		for _, id := range as[[]string](m["queue"]) {
			if !seen[id] {
				unique = append(unique, id)
				seen[id] = true
			}
		}
		saved := playingOnline.call(object{"cmd": "exchange", "songIds": unique})
		return object{"items": items, "onlineSongs": get(saved, "songs"), "originalOrder": items, "currentSongId": m["current"], "positionMs": max(int64(0), longValue(m["position"])), "currentIndex": m["index"]}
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

func overlayControl(m object) object {
	visible, editing := m["visible"] == true, m["editing"] == true
	switch m["actionName"] {
	case "hide", "lock", "close":
		visible, editing = false, false
	case "toggle":
		visible, editing = !visible, false
	case "style":
		editing = visible && !editing
	}
	delay := 0
	if visible && !editing {
		delay = 8000
	}
	return object{"visible": visible, "editing": editing, "timeout": delay, "size": max(14, min(40, integer(m["size"])))}
}

func OverlayDrag(moving bool, dx, dy float32, slop, x, y, w, h, sw, sh int) int64 {
	if !moving && dx*dx+dy*dy <= float32(slop*slop) {
		return -1
	}
	round := func(start int, delta float32) int { return int(math.Floor(float64(float32(start)+delta) + 0.5)) }
	return OverlayPosition(round(x, dx), round(y, dy), w, h, sw, sh)
}
func OverlayWidth(screen int, density float32) int {
	return min(screen-int(24*density), int(520*density))
}
func ThumbnailSample(w, h int) int {
	if min(w, h) <= 0 {
		return 0
	}
	size := 1
	for max(w, h)/size >= 320 {
		size *= 2
	}
	return size
}

// 只记录音源和服务器名称，不记录播放地址或令牌。
func PlaybackReport(message string, code int, source string, http int, title, uri, host *string) contract.PlaybackFailure {
	m := object{"cmd": "failure", "message": message, "code": code}
	if source != "" {
		m["sourceType"] = source
	}
	if http != 0 {
		m["http"] = http
	}
	if title != nil {
		m["name"] = *title
	}
	if host != nil {
		m["host"] = *host
	}
	if uri != nil {
		if ref := parseURI(*uri); ref != nil {
			m["platform"] = ref["platform"]
			m["script"] = ref["sourceId"]
		}
	}
	return as[contract.PlaybackFailure](mediaPlan(m))
}

// FocusSize 将通知大图等比缩小到 128 像素内，无固有尺寸的方向按上限处理。
func FocusSize(width, height int) (int, int) {
	const limit = 128
	if width <= 0 {
		width = limit
	}
	if height <= 0 {
		height = limit
	}
	scale := min(1.0, float64(limit)/float64(max(width, height)))
	return max(1, int(float64(width)*scale)), max(1, int(float64(height)*scale))
}
