package metadata

import (
	"encoding/json"
	"muses/mygo-client/internal/contract"
	"slices"
)

func LXRequestPlan(raw string) (contract.HttpPlan, bool) {
	if !json.Valid([]byte(raw)) {
		return contract.HttpPlan{}, false
	}
	p := as[contract.HttpPlan](requestPlan(object{"cmd": "script", "raw": raw}))
	return p, slices.Contains([]string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}, p.Method)
}

func LXInvokeScript(path, method, quality, descriptor string) string {
	ref := parseURI(path)
	platform := val(ref, "platform")
	row := obj(lxDescriptor(descriptor), platform)
	actions, _ := row["actions"].([]string)
	if !slices.Contains(actions, method) {
		return ""
	}
	if quality == "" {
		quality = val(ref, "quality")
	}
	if method == "musicUrl" {
		keys, _ := row["qualitys"].([]string)
		if len(keys) > 0 && !slices.Contains(keys, quality) {
			quality = keys[0]
			for _, q := range []string{"320k", "128k", "flac"} {
				if slices.Contains(keys, q) {
					quality = q
					break
				}
			}
		}
	}
	js, _ := lx(object{"cmd": "request", "raw": val(ref, "musicInfoJson"), "method": method, "quality": quality, "platform": platform, "slot": "desktop"}).(string)
	return js
}
func LXResponse(method, raw string) string {
	result := lx(object{"cmd": "response", "method": method, "raw": raw})
	if method == "lyric" {
		if first(val(result, "lxlyric"), val(result, "lyric")) != "" {
			return jsJSON(result)
		}
		return ""
	}
	return val(result)
}
