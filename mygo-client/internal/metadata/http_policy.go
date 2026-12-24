package metadata

import (
	"math"
	"net/url"
	"strings"
)

func httpPolicy(m object) any {
	switch m["cmd"] {
	case "base":
		raw := str(m, "raw")
		if raw == "" {
			raw = val(m, "default")
		}
		raw = strings.TrimRight(raw, "/")
		u, e := url.Parse(raw)
		if e != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(raw, "?#") {
			return nil
		}
		return raw
	case "profile":
		stream := m["stream"] == true
		return object{"direct": stream, "limited": !stream, "connect": 15, "read": 30, "write": 60}
	case "reserve":
		now, interval, next := longValue(m["now"]), longValue(m["interval"]), longValue(m["next"])
		base := max(now, next)
		if base > math.MaxInt64-interval {
			return []int64{max(0, base-now), math.MaxInt64}
		}
		return []int64{max(0, base-now), base + interval}
	case "cover":
		limit := longValue(m["limit"])
		if limit <= 0 || longValue(m["length"]) > limit {
			return nil
		}
		if m["verify"] == true {
			return object{"buffer": 16, "maximum": 16, "probe": true}
		}
		return object{"buffer": min(8192, limit), "maximum": limit, "probe": false}
	case "response":
		status := integer(m["status"])
		if m["head"] == true {
			if status == 401 || status == 403 {
				return object{"auth": true, "error": "WebDAV 认证失败"}
			}
			m["cmd"] = "etag"
			return object{"etag": transport(m)}
		}
		if status/100 == 2 {
			return object{"success": true}
		}
		if status == 429 && m["conditional"] != true {
			m["cmd"] = "retry"
			return object{"limited": true, "wait": transport(m)}
		}
		if m["dav"] == true {
			m["cmd"] = "dav"
			return object{"error": transport(m), "auth": m["conditional"] != true && (status == 401 || status == 403)}
		}
		return object{"success": false}
	}
	return nil
}
