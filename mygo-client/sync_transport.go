package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const maxDeviceBytes = 20 << 20

var devicePattern = regexp.MustCompile(`^[a-f0-9-]{36}$`)
var deviceFile = regexp.MustCompile(`^device-([a-f0-9-]{36})\.json$`)

type syncConfig struct {
	URL       string `json:"url"`
	Username  string `json:"username"`
	Directory string `json:"directory"`
}

func (c syncConfig) root() (*url.URL, error) {
	u, err := validateWebDavURL(c.URL)
	if err != nil || strings.ContainsAny(c.URL, "#\\") || strings.TrimSpace(c.Username) == "" || strings.Contains(c.Username, ":") {
		return nil, errors.New("请输入有效的同步地址和账号")
	}
	dir := strings.Trim(c.Directory, "/")
	for _, part := range strings.Split(dir, "/") {
		if strings.TrimSpace(part) == "" || part == "." || part == ".." || strings.ContainsAny(part, "\\%\x00") {
			return nil, errors.New("请输入有效的同步目录")
		}
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/" + dir + "/"
	u.RawPath = ""
	return u, nil
}

type syncDAV struct {
	root     *url.URL
	user     string
	password []byte
}

var syncHTTP = &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type syncDocument struct {
	body []byte
	tag  string
}

func (d syncDAV) request(ctx context.Context, method, id string, body []byte, old *syncDocument) (*syncDocument, error) {
	target := d.root.String()
	if id != "" {
		if !devicePattern.MatchString(id) {
			return nil, errors.New("同步设备标识无效")
		}
		target += "device-" + id + ".json"
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(d.user, string(d.password))
	limit := maxDeviceBytes
	switch method {
	case "PROPFIND":
		req.Header.Set("Depth", "1")
		req.Header.Set("Content-Type", "application/xml")
		limit = 1 << 20
	case "PUT":
		if len(body) > maxDeviceBytes {
			return nil, errors.New("同步数据过大")
		}
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		if old == nil {
			req.Header.Set("If-None-Match", "*")
		} else if old.tag != "" && !strings.HasPrefix(old.tag, "W/") {
			req.Header.Set("If-Match", old.tag)
		}
	}
	res, err := syncHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	switch code := res.StatusCode; {
	case method == "MKCOL" && code == 405, method == "GET" && code == 404:
		return nil, nil
	case code == 401 || code == 403:
		return nil, errors.New("WebDAV 认证或权限不足，请检查账号和应用密码")
	case code == 409:
		return nil, errors.New("同步目录的上级目录不存在，请先创建上级目录")
	case code == 412:
		return nil, errors.New("远端数据已变化，请重新同步")
	case code == 429:
		return nil, errors.New("WebDAV 请求过于频繁，请稍后重试")
	case code >= 300 && code < 400:
		return nil, errors.New("WebDAV 地址发生重定向，请填写最终地址")
	case code < 200 || code >= 300:
		return nil, fmt.Errorf("WebDAV 请求失败（HTTP %d）", code)
	}
	if method == "PUT" || method == "MKCOL" {
		return nil, nil
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > limit {
		return nil, errors.New("WebDAV 响应过大")
	}
	return &syncDocument{raw, res.Header.Get("ETag")}, nil
}

func (d syncDAV) list(ctx context.Context) ([]string, error) {
	if _, err := d.request(ctx, "MKCOL", "", nil, nil); err != nil {
		return nil, err
	}
	doc, err := d.request(ctx, "PROPFIND", "", []byte(webDavPropfindBody), nil)
	if err != nil {
		return nil, err
	}
	var listing struct {
		XMLName   xml.Name `xml:"multistatus"`
		Responses []struct {
			Href string `xml:"href"`
		} `xml:"response"`
	}
	if bytes.Contains(doc.body, []byte("<!DOCTYPE")) || bytes.Contains(doc.body, []byte("<!ENTITY")) || xml.Unmarshal(doc.body, &listing) != nil {
		return nil, errors.New("WebDAV 目录响应格式异常")
	}
	seen := map[string]bool{}
	var ids []string
	for _, entry := range listing.Responses {
		u, err := d.root.Parse(strings.TrimSpace(entry.Href))
		if err != nil || u.User != nil || u.Scheme != d.root.Scheme || !strings.EqualFold(u.Hostname(), d.root.Hostname()) || effectivePort(u) != effectivePort(d.root) || u.RawQuery != "" || u.Fragment != "" {
			continue
		}
		name, ok := strings.CutPrefix(u.Path, d.root.Path)
		m := deviceFile.FindStringSubmatch(name)
		if !ok || m == nil || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		ids = append(ids, m[1])
		if len(ids) > 100 {
			return nil, errors.New("同步设备文件过多，请检查同步目录")
		}
	}
	return ids, nil
}

func (d syncDAV) publish(ctx context.Context, id string, body []byte, old *syncDocument) error {
	if old != nil && (old.tag == "" || strings.HasPrefix(old.tag, "W/")) {
		current, err := d.request(ctx, "GET", id, nil, nil)
		if err != nil {
			return err
		}
		if current == nil || !bytes.Equal(current.body, old.body) {
			return errors.New("远端数据已变化，请重新同步")
		}
		old = current
	}
	if _, err := d.request(ctx, "PUT", id, body, old); err != nil {
		return err
	}
	saved, err := d.request(ctx, "GET", id, nil, nil)
	if err != nil {
		return err
	}
	if saved == nil || !bytes.Equal(saved.body, body) {
		return errors.New("远端同步数据校验失败，请重试")
	}
	return nil
}
