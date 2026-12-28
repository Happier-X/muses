package metadata

import (
	"bytes"
	"encoding/json"
	"math"
	"mime/multipart"
	"net/url"
	"strings"

	"muses/mygo-client/internal/contract"
)

const lxAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"

// 按输入顺序编码表单，避免脚本的请求签名因映射顺序变化失效。
func orderedForm(raw, key string, fields object) []string {
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &obj) != nil {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(obj[key]))
	if _, err := d.Token(); err != nil {
		return nil
	}
	var keys []string
	seen := map[string]bool{}
	for d.More() {
		k, e := d.Token()
		var value json.RawMessage
		if e != nil || d.Decode(&value) != nil {
			break
		}
		name, ok := k.(string)
		if ok && fields[name] != nil && !seen[name] {
			keys = append(keys, name)
			seen[name] = true
		}
	}
	return keys
}

// LXReadPlan 仅将无正文的只读请求交给已启用脚本的原生初始化流程，其他请求由宿主完整执行。
func LXReadPlan(raw string) (contract.HttpPlan, bool) {
	var options object
	if !decode([]byte(raw), &options) || options == nil {
		return contract.HttpPlan{}, false
	}
	method := strings.ToUpper(first(val(options, "method"), "GET"))
	if (method != "GET" && method != "HEAD") || options["body"] != nil || options["form"] != nil || options["formData"] != nil {
		return contract.HttpPlan{}, false
	}
	plan := as[contract.HttpPlan](requestPlan(object{"cmd": "script", "raw": raw}))
	return plan, plan.Method == method
}

func requestPlan(m object) any {
	if m["cmd"] == "scrape" {
		return object{"method": "GET", "headers": m["headers"], "timeout": 15000, "connect": 10000, "read": 10000}
	}
	if m["cmd"] == "lyrics" {
		method := "GET"
		if m["body"] != nil {
			method = "POST"
		}
		read := int64(20000)
		if seconds := longValue(m["seconds"]); seconds > 0 && seconds <= math.MaxInt64/1000 {
			read = seconds * 1000
		}
		return object{"method": method, "headers": m["headers"], "body": m["body"], "connect": 15000, "read": read}
	}
	m["cmd"] = "options"
	result := obj(lx(m))
	headers := obj(result, "headers")
	if headers == nil {
		headers = object{}
		result["headers"] = headers
	}
	hasAgent, contentType := false, ""
	for key := range headers {
		if strings.EqualFold(key, "user-agent") {
			hasAgent = true
		}
		if strings.EqualFold(key, "content-type") {
			contentType = val(headers, key)
			delete(headers, key)
		}
	}
	if !hasAgent {
		headers["User-Agent"] = lxAgent
	}
	raw := val(m, "raw")
	switch {
	case result["form"] != nil:
		form := obj(result, "form")
		parts := []string{}
		for _, key := range orderedForm(raw, "form", form) {
			parts = append(parts, url.QueryEscape(key)+"="+url.QueryEscape(val(form, key)))
		}
		result["body"] = strings.Join(parts, "&")
		contentType = "application/x-www-form-urlencoded"
	case result["formData"] != nil:
		form := obj(result, "formData")
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for _, key := range orderedForm(raw, "formData", form) {
			if strings.ContainsAny(key, "\r\n") || w.WriteField(key, val(form, key)) != nil {
				return nil
			}
		}
		if w.Close() != nil {
			return nil
		}
		result["body"] = buf.String()
		contentType = w.FormDataContentType()
	case result["body"] != nil && contentType == "":
		contentType = "application/json"
	}
	if contentType != "" {
		headers["Content-Type"] = contentType
	}
	delete(result, "form")
	delete(result, "formData")
	if timeout := result["timeout"]; timeout != nil {
		result["connect"], result["read"] = timeout, timeout
	} else {
		result["timeout"], result["connect"], result["read"] = 20000, 10000, 20000
	}
	return result
}
