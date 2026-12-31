package metadata

import (
	"encoding/base64"
	"fmt"
	"muses/mygo-client/internal/contract"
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
		return reconcileScripts(val(m, "mode"), decodedStrings(m["stored"]), decodedStrings(m["running"]), as[[]bool](m["same"]))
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

// 刷新按存储顺序重建列表。增量登记只替换变动项，同编号以最后一份源码为准。
func reconcileScripts(mode string, stored, running []string, same []bool) contract.ScriptChanges {
	plan := contract.ScriptChanges{Slots: []contract.ScriptSlot{}, Drop: []int32{}}
	latest := make(map[string]int, len(stored))
	for i, id := range stored {
		latest[id] = i
	}
	retained := make(map[string]int, len(running))
	for i, id := range running {
		_, incoming := latest[id]
		_, duplicate := retained[id]
		unchanged := i < len(same) && same[i]
		keep := !incoming && mode != "refresh" || incoming && mode != "remove" && unchanged
		if !keep || duplicate {
			plan.Drop = append(plan.Drop, int32(i))
			continue
		}
		retained[id] = i
		if mode != "refresh" {
			plan.Slots = append(plan.Slots, contract.ScriptSlot{Index: int32(i), Reuse: true})
		}
	}
	if mode == "remove" {
		return plan
	}
	for i, id := range stored {
		if latest[id] != i {
			continue
		}
		if index, ok := retained[id]; ok {
			if mode == "refresh" {
				plan.Slots = append(plan.Slots, contract.ScriptSlot{Index: int32(index), Reuse: true})
			}
		} else {
			plan.Slots = append(plan.Slots, contract.ScriptSlot{Index: int32(i)})
		}
	}
	return plan
}
