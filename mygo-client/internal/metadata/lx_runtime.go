package metadata

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
)

func lxRuntime(m object) any {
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
		// 同一编号且内容未修改的实例保留原位，以免中断正在解析的请求。
		keep := []int{}
		add := []int{}
		seen := map[string]bool{}
		for i, row := range list(m, "running") {
			if get(row, "same") == true {
				keep = append(keep, i)
				seen[val(row, "id")] = true
			}
		}
		for i, id := range list(m, "stored") {
			if !seen[val(id)] {
				seen[val(id)] = true
				add = append(add, i)
			}
		}
		return object{"keep": keep, "add": add}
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
