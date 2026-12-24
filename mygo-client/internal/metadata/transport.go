package metadata

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"math"
	"strconv"
	"strings"
)

var domains = map[string]string{
	"gdstudio.xyz": "gdstudio", "163.com": "wy", "126.net": "wy", "qq.com": "tx", "gtimg.cn": "tx", "kuwo.cn": "kw", "kugou.com": "kg", "kugou.net": "kg", "migu.cn": "mg", "apple.com": "itunes", "mzstatic.com": "itunes", "lrclib.net": "lrclib", "musicbrainz.org": "musicbrainz",
}

func retryAfter(text string, now int64) any {
	text = strings.TrimSpace(text)
	if sec, e := strconv.ParseInt(text, 10, 64); e == nil {
		if sec <= 0 {
			return int64(0)
		}
		return min(sec, int64(math.MaxInt64/1000)) * 1000
	}
	if ms, ok := responseTime(text).(int64); ok {
		return max(ms-now, 0)
	}
	return nil
}
func coverHeader(m object) bool {
	if integer(m["length"]) > integer(m["limit"]) {
		return false
	}
	mime, _, _ := strings.Cut(strings.ToLower(val(m, "mime")), ";")
	if m["mime"] != nil && !strings.HasPrefix(mime, "image/") && mime != "application/octet-stream" {
		return false
	}
	data, e := base64.StdEncoding.DecodeString(val(m, "prefix"))
	if e != nil {
		return false
	}
	for _, prefix := range []string{"\xff\xd8\xff", "\x89PNG\r\n\x1a\n", "GIF8", "BM"} {
		if bytes.HasPrefix(data, []byte(prefix)) {
			return true
		}
	}
	return len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
}
func transport(m object) any {
	status := integer(m["status"])
	switch m["cmd"] {
	case "provider":
		host := strings.ToLower(val(m, "host"))
		for domain, key := range domains {
			if host == domain || strings.HasSuffix(host, "."+domain) {
				return key
			}
		}
		return host
	case "failure":
		switch status {
		case 429:
			return "RATE_LIMITED"
		case 401, 403:
			return "AUTH"
		case 408, 504:
			return "TIMEOUT"
		}
		if status >= 500 && status <= 599 {
			return "SERVER"
		}
		return "RESPONSE"
	case "image":
		return coverHeader(m)
	case "delay", "retry":
		now, _ := strconv.ParseInt(val(m, "now"), 10, 64)
		v := retryAfter(val(m, "header"), now)
		if m["cmd"] == "delay" {
			return v
		}
		if status != 429 || integer(m["attempt"]) >= 1 {
			return nil
		}
		if v == nil {
			return 1000
		}
		return min(v.(int64), int64(8000))
	case "url":
		const hex = "0123456789ABCDEF"
		var out strings.Builder
		for _, c := range []byte(val(m, "raw")) {
			if c < 128 {
				out.WriteByte(c)
			} else {
				out.WriteByte('%')
				out.WriteByte(hex[c>>4])
				out.WriteByte(hex[c&15])
			}
		}
		return out.String()
	case "etag":
		v := val(m, "tag")
		if status/100 == 2 && len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' && !strings.ContainsAny(v[1:len(v)-1], "\"\r\n") {
			return v
		}
	case "dav":
		if status/100 == 2 {
			return nil
		}
		if status == 412 && m["conditional"] == true {
			return "远端文件已经变化，已停止补传"
		}
		verb := "下载失败"
		if m["upload"] == true {
			verb = "上传失败"
		}
		if status == 401 || status == 403 {
			verb = "WebDAV 认证失败"
		}
		return fmt.Sprintf("%s（HTTP %d）", verb, status)
	}
	return nil
}
