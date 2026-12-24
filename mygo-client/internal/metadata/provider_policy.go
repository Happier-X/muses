package metadata

var providerMessages = object{
	"RATE_LIMITED": "请求过于频繁，请稍后重试", "AUTH": "鉴权失效或接口拒绝访问，请检查来源配置",
	"TIMEOUT": "请求超时，请稍后重试", "SERVER": "来源服务异常，请稍后重试", "RESPONSE": "接口返回异常，请稍后重试",
	"NETWORK": "网络连接失败，请检查网络后重试", "UNKNOWN": "请求失败，请稍后重试",
}

func providerPolicy(m object) any {
	switch m["cmd"] {
	case "messages":
		return providerMessages
	case "kind":
		if m["status"] != nil {
			m["cmd"] = "failure"
			return transport(m)
		}
		switch {
		case m["timeout"] == true:
			return "TIMEOUT"
		case m["invalid"] == true:
			return "RESPONSE"
		case m["network"] == true:
			return "NETWORK"
		}
		return "UNKNOWN"
	case "expected":
		return integer(m["status"]) == 404 && (m["optional"] == true || m["host"] == "lrclib.net" && m["path"] == "/api/get")
	case "permit":
		m["cmd"] = "provider"
		key := transport(m)
		delay := max(0, longValue(m["interval"]))
		if key == "musicbrainz" {
			delay = max(1000, delay)
		}
		return object{"key": key, "interval": delay}
	case "delay":
		d := max(0, longValue(m["interval"]))
		return min(d, max(0, d-(longValue(m["now"])-longValue(m["last"]))))
	}
	return nil
}
