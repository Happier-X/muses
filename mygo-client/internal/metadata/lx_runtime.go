package metadata

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
)

const AudioProbeTimeoutMS = 4000

func lxRuntime(m object) any {
	const initial = 12000
	const fallback = 7000
	const limit = 4
	switch m["cmd"] {
	case "policy":
		return object{"total": 50000, "probe": AudioProbeTimeoutMS, "alternatives": 15000}
	case "attempt":
		sources := list(m, "platforms")
		steps := []object{}
		if len(sources) > 0 {
			if slices.Contains(sources, m["platform"]) {
				steps = append(steps, object{"index": -1, "timeout": initial})
			}
			for i := range limit {
				steps = append(steps, object{"index": i, "timeout": fallback})
			}
		}
		return steps
	}
	switch m["cmd"] {
	case "invoke":
		platform, method := val(m, "platform"), val(m, "method")
		if m["actions"] == nil {
			return object{"error": fmt.Sprintf("脚本未声明源 '%s'", platform)}
		}
		if !slices.Contains(list(m, "actions"), any(method)) {
			return object{"error": fmt.Sprintf("源 '%s' 不支持 action '%s'", platform, method)}
		}
		m["cmd"] = "request"
		script := lx(m)
		if script == nil {
			return object{"error": "musicInfo 不是合法 JSON 对象"}
		}
		return object{"script": script}
	case "init":
		if m["timeout"] == true {
			return "脚本初始化超时，未收到 inited 事件。"
		}
		if m["missing"] == true {
			return "脚本未发送 inited 事件（初始化失败）。请确认脚本完整且为洛雪自定义源格式。"
		}
		return "脚本执行失败：" + val(m, "reason")
	case "sync":
		return reconcileScripts(val(m, "mode"), as[[]string](m["stored"]), as[[]string](m["running"]), as[[]bool](m["same"]))
	case "load":
		indices := []int{}
		for i, id := range list(m, "stored") {
			if !slices.Contains(list(m, "exclude"), id) {
				indices = append(indices, i)
			}
		}
		return indices
	case "providers":
		ids := []int{}
		for i, decl := range list(m, "declarations") {
			if decl != nil && (m["method"] == nil || slices.Contains(list(decl, "actions"), m["method"])) {
				ids = append(ids, i)
			}
		}
		return ids
	case "tools":
		return []string{"md5", "randomBytes", "aesEncrypt", "rsaEncrypt", "bufferFrom", "bufferToString", "inflate", "deflate"}
	case "tool":
		input := val(m, "input")
		call := object{"input": input, "format": m["second"]}
		binary := false
		switch m["method"] {
		case "randomBytes":
			call["cmd"] = "random"
			call["size"] = m["size"]
		case "md5":
			call["cmd"] = "md5"
		case "aesEncrypt", "rsaEncrypt":
			call["cmd"] = strings.TrimSuffix(val(m, "method"), "Encrypt")
			call["data"] = base64.StdEncoding.EncodeToString([]byte(input))
			if call["cmd"] == "aes" {
				call["key"] = m["third"]
				call["iv"] = m["fourth"]
			} else {
				call["key"] = m["second"]
			}
		case "bufferFrom":
			call["cmd"] = "from"
			binary = true
		case "bufferToString", "inflate", "deflate":
			call["cmd"] = m["method"]
			if call["cmd"] == "bufferToString" {
				call["cmd"] = "to"
			} else {
				binary = true
			}
			raw := []byte{}
			for _, v := range input {
				if v > 255 {
					v = '?'
				}
				raw = append(raw, byte(v))
			}
			call["data"] = base64.StdEncoding.EncodeToString(raw)
		default:
			return nil
		}
		result := lxCodec(call)
		if !binary || result == nil {
			return result
		}
		data, err := base64.StdEncoding.DecodeString(val(result))
		if err != nil {
			return nil
		}
		var buf strings.Builder
		for _, v := range data {
			buf.WriteRune(rune(v))
		}
		return buf.String()
	}
	return nil
}

// 初次登记和手工替换把新版本排到末尾，刷新保留未变的实例。只传编号与比较结果，脚本正文不来回传输。
func reconcileScripts(mode string, stored, running []string, same []bool) object {
	keep, drop, add := []int{}, []int{}, []int{}
	latest := map[string]int{}
	for i, id := range stored {
		latest[id] = i
	}
	retained := map[string]bool{}
	for i, id := range running {
		_, incoming := latest[id]
		preserve := !incoming
		if mode == "refresh" {
			preserve = incoming && i < len(same) && same[i]
		}
		if preserve {
			keep = append(keep, i)
			retained[id] = true
		} else {
			drop = append(drop, i)
		}
	}
	for i, id := range stored {
		if mode != "remove" && !retained[id] && latest[id] == i {
			add = append(add, i)
		}
	}
	return object{"keep": keep, "drop": drop, "add": add}
}
