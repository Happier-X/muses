package metadata

import (
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
)

//go:embed lx_bootstrap.js
var lxBootstrap string

// LX 的脚本列表、导入及运行期共用同一套头部解析。
func LXMeta(source string) map[string]string {
	meta := map[string]string{}
	_, tail, ok := strings.Cut(source, "/*")
	if !ok {
		return meta
	}
	block, _, ok := strings.Cut(tail, "*/")
	if !ok {
		return meta
	}
	for line := range strings.SplitSeq(strings.ReplaceAll(strings.TrimPrefix(block, "!"), "\r", "\n"), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "*"))
		i := strings.IndexAny(line, " \t")
		if i < 2 || line[0] != '@' {
			continue
		}
		k := strings.ToLower(line[1:i])
		switch k {
		case "name", "version", "description", "homepage", "author":
			if meta[k] == "" {
				if v := strings.TrimSpace(line[i:]); v != "" {
					meta[k] = v
				}
			}
		}
	}
	return meta
}

// LXBootstrap 让独立预检和宿主执行使用相同的脚本环境。
func LXBootstrap(raw string) string {
	meta := LXMeta(raw)
	meta["rawScript"] = raw
	return lxBootstrap + "\nglobalThis.lx.currentScriptInfo = " + jsJSON(meta) + ";"
}

type LXCapabilities struct {
	Platforms, QualityKeys []string
}

// LXDeclaredCapabilities 按平台顺序展开音质，和宿主使用相同的声明解析规则。
func LXDeclaredCapabilities(raw string) *LXCapabilities {
	sources := lxDescriptor(raw)
	if len(sources) == 0 {
		return nil
	}
	result := &LXCapabilities{Platforms: slices.Sorted(maps.Keys(sources))}
	for _, name := range result.Platforms {
		keys, _ := obj(sources[name])["qualitys"].([]string)
		result.QualityKeys = append(result.QualityKeys, keys...)
	}
	return result
}

func lxDescriptor(raw string) object {
	var data object
	decode([]byte(raw), &data)
	out := object{}
	for name, v := range obj(data, "sources") {
		if obj(v) == nil {
			continue
		}
		row := object{"platform": name}
		copyText(row, obj(v), "name", "type")
		for _, key := range []string{"actions", "qualitys"} {
			values := []string{}
			for _, x := range list(v, key) {
				if s, ok := scalar(x); ok {
					values = append(values, s)
				}
			}
			row[key] = values
		}
		out[name] = row
	}
	return out
}

func jsJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
func lx(m object) any {
	raw := val(m, "raw")
	switch m["cmd"] {
	case "meta":
		return LXMeta(raw)
	case "boot":
		return LXBootstrap(raw)
	case "descriptor":
		return lxDescriptor(raw)
	case "request":
		var info object
		if !json.Valid([]byte(raw)) || !decode([]byte(raw), &info) || info == nil {
			return nil
		}
		args := object{"musicInfo": info}
		if m["method"] == "musicUrl" {
			args["type"] = m["quality"]
		}
		payload := object{"source": m["platform"], "action": m["method"], "info": args}
		slot := jsJSON(m["slot"])
		return `(async () => {
    try {
        const handler = globalThis.__lxHandlers['request'];
        if (typeof handler !== 'function') throw new Error('脚本未注册 request handler');
        const result = await handler(` + jsJSON(payload) + `);
        globalThis.__native.resolve(` + slot + `, result === undefined ? null : JSON.stringify(result));
    } catch (err) {
        globalThis.__native.reject(` + slot + `, (err && err.message) ? err.message : String(err));
    }
})();`
	case "response":
		var v any
		if !decode([]byte(raw), &v) {
			return nil
		}
		if m["method"] == "lyric" {
			if obj(v) == nil {
				return nil
			}
			x := object{}
			copyText(x, obj(v), "lyric", "tlyric", "rlyric", "lxlyric")
			return x
		}
		if obj(v) != nil {
			v = get(v, "url")
		}
		if s, ok := scalar(v); ok && strings.TrimSpace(s) != "" {
			return s
		}
	case "options":
		var options object
		decode([]byte(raw), &options)
		result := object{"method": strings.ToUpper(first(val(options, "method"), "GET"))}
		for _, key := range []string{"headers", "form", "formData"} {
			if entries := obj(options, key); entries != nil {
				out := object{}
				for k, v := range entries {
					if s, ok := scalar(v); ok {
						out[k] = s
					}
				}
				result[key] = out
			}
		}
		if n, err := strconv.ParseInt(val(options, "timeout"), 10, 64); err == nil && n > 0 {
			result["timeout"] = n
		}
		if body := options["body"]; body != nil {
			if s, ok := scalar(body); ok {
				result["body"] = s
			} else {
				var rawFields map[string]json.RawMessage
				if json.Unmarshal([]byte(raw), &rawFields) == nil {
					result["body"] = string(rawFields["body"])
				}
			}
		}
		return result
	}
	return nil
}
