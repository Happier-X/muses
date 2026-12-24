package metadata

import (
	"muses/mygo-client/internal/contract"
	"slices"
	"strconv"
	"strings"
)

func playerCommand(m object) any {
	cmd := strings.TrimPrefix(val(m, "method"), "/player/")
	queue := list(m, "queue")
	args := obj(m, "args")
	problem := func(msg string) object { return object{"error": msg} }
	id, _ := args["songId"].(string)
	plan := object{"cmd": cmd}
	switch cmd {
	case "source-remove":
		switch args["type"] {
		case "LOCAL", "WEBDAV":
			plan["removed"] = args["songIds"]
		case "ONLINE":
			plan["online"] = true
		default:
			return problem("请选择本地、WebDAV 或在线音源")
		}
	case "notice":
		if m["snapshot"] == true && m["history"] == true {
			return "删除成功"
		}
		return "删除成功，部分播放记录未能清理"
	case "play":
		if !slices.Contains(list(args, "songIds"), any(id)) {
			return problem("歌曲已不在曲库中")
		}
		plan["saved"] = args["scope"] == "favorites"
	case "retry", "clear-error":
		if args["songId"] == nil || id != val(m, "current") {
			return object{"cmd": "state"}
		}
		plan["cmd"] = "clear-error"
		if cmd == "retry" && m["current"] != nil && len(queue) > 0 {
			plan["index"] = max(0, slices.Index(queue, any(id)))
		}
	case "queue-add":
		if slices.Contains(queue, any(id)) {
			plan["cmd"] = "state"
		}
	case "queue-play", "queue-remove":
		i, err := strconv.Atoi(val(args, "index"))
		if err != nil || i < 0 || i >= len(queue) || queue[i] != id {
			return problem("播放队列已变化，请重新选择")
		}
		plan["index"] = i
	case "queue-clear":
		if list(args, "expected") == nil || !slices.Equal(queue, list(args, "expected")) {
			return problem("播放队列已变化，请重新确认")
		}
	case "repeat":
		i := slices.Index(contract.Wires(contract.RepeatMode("")), val(args, "mode"))
		if i < 0 {
			return problem("无效的循环模式")
		}
		plan["mode"] = i
	case "seek":
		if m["current"] == nil || m["current"] != id {
			return problem("歌曲已切换，请重新调整进度")
		}
		duration := longValue(m["duration"])
		if duration <= 0 {
			return problem("当前歌曲尚未就绪")
		}
		pos, e := strconv.ParseInt(val(args, "positionMs"), 10, 64)
		if e != nil {
			return problem("无效的播放位置")
		}
		plan["position"] = min(duration, max(0, pos))
	case "toggle", "shuffle", "previous", "next", "state":
	case "track", "source":
		song := obj(m, "song")
		row := object{"hasCover": str(song, "coverUri") != ""}
		for _, k := range []string{"id", "title", "artist", "album", "durationMs"} {
			row[k] = song[k]
		}
		if song["sourceType"] != "ONLINE" {
			row["qualityLabel"] = m["label"]
		}
		if cmd == "track" {
			return row
		}
		loc := object{"kind": "file", "path": song["path"]}
		if song["sourceType"] == "WEBDAV" {
			return problem("WebDAV 播放由客户端处理")
		}
		if song["sourceType"] == "ONLINE" {
			loc = object{"kind": "http", "url": m["resolved"]}
		}
		return object{"song": row, "sourceType": song["sourceType"], "location": loc}
	case "directory":
		target := val(m, "target")
		for _, raw := range list(m, "roots") {
			root := strings.TrimRight(val(raw), "/")
			if target == root || strings.HasPrefix(target, root+"/") {
				return true
			}
		}
		return false
	default:
		return problem("未知操作")
	}
	switch plan["cmd"] {
	case "play", "queue-add":
		if id == "" {
			return problem("缺少曲目编号")
		}
		plan["songId"] = id
		if cmd == "play" {
			plan["ordered"] = args["songIds"]
			if shuffle, ok := args["shuffle"].(bool); ok {
				plan["shuffle"] = shuffle
			}
		}
	case "source-remove":
		plan["source"] = args["id"]
	case "shuffle":
		enabled, ok := args["enabled"].(bool)
		if !ok {
			return problem("无效的随机播放设置")
		}
		plan["shuffle"] = enabled
	}
	m["plan"] = plan
	plan["effects"] = mediaEffects(m)
	return plan
}

// 显示序号和播放器的内部序号在随机播放时不同。所有操作都针对同一份时间轴快照。
func mediaEffects(m object) []contract.PlayerEffect {
	plan := obj(m, "plan")
	effects := []contract.PlayerEffect{}
	emit := func(op string) { effects = append(effects, contract.PlayerEffect{Op: op}) }
	index := func(op string, i int) { effects = append(effects, contract.PlayerEffect{Op: op, Index: int32(i)}) }
	order := as[[]int](m["order"])
	switch plan["cmd"] {
	case "toggle":
		if m["playing"] == true {
			emit("pause")
		} else {
			emit("play")
		}
	case "clear-error", "queue-play", "queue-remove":
		if plan["cmd"] == "clear-error" {
			emit("clearError")
		}
		i := integer(plan["index"])
		if plan["index"] == nil || i < 0 || i >= len(order) {
			break
		}
		if plan["cmd"] == "queue-remove" {
			index("remove", order[i])
			break
		}
		emit("reset")
		index("select", order[i])
		if m["idle"] == true {
			emit("prepare")
		}
		emit("ready")
	case "queue-clear":
		emit("reset")
		emit("clear")
	case "shuffle":
		emit("shuffle")
	case "repeat":
		if integer(plan["mode"]) == 0 {
			emit("one")
		} else {
			emit("all")
		}
	case "seek":
		emit("seek")
	case "next", "previous":
		emit("reset")
		if len(order) <= 1 {
			emit("restart")
			break
		}
		delta := 1
		if plan["cmd"] == "previous" {
			delta = -1
		}
		target := sessionPlan(object{"cmd": "skip", "index": m["position"], "order": m["order"], "delta": delta}).(int)
		if target >= 0 {
			index("select", target)
		}
	}
	return effects
}
