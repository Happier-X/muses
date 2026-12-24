package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

const (
	webDavPathsPrefix  = "muses:webdav-paths:v1:"
	webDavPropfindBody = `<?xml version="1.0" encoding="utf-8" ?><d:propfind xmlns:d="DAV:"><d:allprop /></d:propfind>`
)

type webDavConnection struct {
	ID, URL, Username string
	password          string
}

type webDavItem struct {
	LegacyURL   string
	Name        string
	URL         string
	IsDirectory bool
}

var (
	webDavResponseBlock = regexp.MustCompile(`(?is)<(?:\w+:)?response\b[^>]*>(.*?)</(?:\w+:)?response>`)
	webDavHrefValue     = regexp.MustCompile(`(?is)<(?:\w+:)?href\b[^>]*>(.*?)</(?:\w+:)?href>`)
	webDavCollectionTag = regexp.MustCompile(`(?is)<(?:\w+:)?collection\b[^>]*(?:/>|>.*?</(?:\w+:)?collection\s*>)`)
	webDavCharset       = regexp.MustCompile(`(?i)charset=([^;\s]+)`)
	webDavXMLEncoding   = regexp.MustCompile(`(?i)<\?xml[^>]*encoding=["']([^"']+)["']`)
)

func decodeWebDavSourcePaths(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	if !strings.HasPrefix(raw, webDavPathsPrefix) {
		return []string{raw}
	}
	var paths []string
	if err := json.Unmarshal([]byte(strings.TrimPrefix(raw, webDavPathsPrefix)), &paths); err != nil {
		return []string{raw}
	}
	result := make([]string, 0, len(paths))
	for _, item := range paths {
		if strings.TrimSpace(item) != "" {
			result = append(result, item)
		}
	}
	return result
}

func loadWebDavSettings(ctx context.Context, id string) (webDavSettings, error) {
	var settings webDavSettings
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		var err error
		settings, err = readWebDavSettings(ctx, tx, id)
		return err
	})
	return settings, err
}

func readWebDavSettings(ctx context.Context, tx *sql.Tx, id string) (webDavSettings, error) {
	var result webDavSettings
	var server, username, storedPath sql.NullString
	err := tx.QueryRowContext(ctx, "SELECT name,url,username,path FROM sources WHERE id=? AND type='WEBDAV'", id).Scan(&result.Name, &server, &username, &storedPath)
	if errors.Is(err, sql.ErrNoRows) {
		return result, errors.New("找不到 WebDAV 音源")
	}
	if err != nil {
		return result, err
	}
	result.ID, result.URL, result.Username = id, server.String, username.String
	result.Paths = decodeWebDavSourcePaths(storedPath.String)
	return result, nil
}

func normalizeWebDavPath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "/"
	}
	if !strings.HasPrefix(value, "/") {
		value = "/" + value
	}
	for strings.Contains(value, "//") {
		value = strings.ReplaceAll(value, "//", "/")
	}
	if len(value) > 1 {
		value = strings.TrimSuffix(value, "/")
	}
	return value
}

func checkedWebDavPath(value string) (string, error) {
	normalized := normalizeWebDavPath(value)
	for _, segment := range strings.Split(normalized, "/") {
		if segment == "." || segment == ".." {
			return "", errors.New("目录路径无效")
		}
	}
	return normalized, nil
}

func parentWebDavPath(value string) *string {
	normalized := normalizeWebDavPath(value)
	if normalized == "/" {
		return nil
	}
	parent := normalized[:strings.LastIndex(normalized, "/")]
	if parent == "" {
		parent = "/"
	}
	return &parent
}

func validateWebDavURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Hostname() == "" || strings.ContainsAny(trimmed, "\\#") || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return nil, errors.New("请输入有效的 WebDAV 服务器地址")
	}
	return parsed, nil
}

func encodeWebDavPath(value string) string {
	normalized := normalizeWebDavPath(value)
	if normalized == "/" {
		return "/"
	}
	var segments []string
	for _, segment := range strings.Split(normalized, "/") {
		if segment != "" {
			segments = append(segments, url.PathEscape(segment))
		}
	}
	return "/" + strings.Join(segments, "/")
}

func buildWebDavURL(server, path string) string {
	return strings.TrimSuffix(strings.TrimSpace(server), "/") + encodeWebDavPath(path)
}

func prepareWebDavSave(args map[string]any) error {
	base, err := validateWebDavURL(stringArg(args, "url"))
	if err != nil {
		return err
	}
	paths, _ := args["paths"].([]string)
	var dirs []string
	for _, raw := range paths {
		dir, err := checkedWebDavPath(raw)
		if err != nil {
			return err
		}
		if !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	if len(dirs) == 0 {
		return errors.New("请至少选择一个音乐目录")
	}
	name := strings.TrimSpace(stringArg(args, "name"))
	if name == "" {
		name = path.Base(dirs[0])
		if name == "/" {
			name = "WebDAV"
		}
	}
	if len(utf16.Encode([]rune(name))) > 80 {
		return errors.New("音源名称最多 80 个字符")
	}
	args["url"], args["name"], args["paths"] = base.String(), name, dirs
	return nil
}

func browseWebDav(ctx context.Context, args map[string]any) (webDavListing, error) {
	connection := webDavConnection{
		ID: stringArg(args, "id"), URL: stringArg(args, "url"),
		Username: stringArg(args, "username"),
	}
	connection.password = stringArg(args, "password")
	base, err := validateWebDavURL(connection.URL)
	if err != nil {
		return webDavListing{}, err
	}
	directory, err := checkedWebDavPath(stringArg(args, "path"))
	if err != nil {
		return webDavListing{}, err
	}
	if connection.password == "" && connection.ID == "" {
		return webDavListing{}, errors.New("请输入 WebDAV 密码")
	}
	username := strings.TrimSpace(connection.Username)
	if username == "" || strings.Contains(username, ":") {
		return webDavListing{}, errors.New("请输入有效的 WebDAV 用户名")
	}
	endpoint := buildWebDavURL(base.String(), directory)
	var items []webDavItem
	if connection.password == "" {
		items, err = listSavedWebDav(ctx, webDavSettings{ID: connection.ID, URL: connection.URL, Username: username}, directory)
	} else {
		items, err = webDavList(ctx, endpoint, username, connection.password)
	}
	if err != nil {
		return webDavListing{}, err
	}
	type directoryEntry struct{ path, name string }
	var matched []directoryEntry
	seen := map[string]bool{}
	for _, item := range items {
		if !item.IsDirectory {
			continue
		}
		relative, ok := relativeWebDavPath(base, item.URL)
		if !ok {
			continue
		}
		parent := parentWebDavPath(relative)
		if parent == nil || *parent != directory {
			continue
		}
		if seen[relative] {
			continue
		}
		seen[relative] = true
		matched = append(matched, directoryEntry{relative, item.Name})
	}
	slices.SortFunc(matched, func(a, b directoryEntry) int {
		return strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name))
	})
	result := webDavListing{Path: directory, Directories: make([]webDavDirectory, 0, len(matched))}
	for _, item := range matched {
		result.Directories = append(result.Directories, webDavDirectory{Name: item.name, Path: item.path})
	}
	return result, nil
}

func stringArg(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return value
}

func relativeWebDavPath(base *url.URL, rawURL string) (string, bool) {
	parsed, err := url.Parse(strings.ReplaceAll(rawURL, " ", "%20"))
	if err != nil || parsed.User != nil || !strings.EqualFold(parsed.Scheme, base.Scheme) ||
		!strings.EqualFold(parsed.Hostname(), base.Hostname()) || effectivePort(parsed) != effectivePort(base) {
		return "", false
	}
	prefix := strings.TrimSuffix(base.Path, "/")
	full := parsed.Path
	if !strings.HasPrefix(full, prefix+"/") {
		return "", false
	}
	path, err := checkedWebDavPath(strings.TrimPrefix(full, prefix))
	return path, err == nil
}

func effectivePort(parsed *url.URL) string {
	if port := parsed.Port(); port != "" {
		return port
	}
	if strings.EqualFold(parsed.Scheme, "https") {
		return "443"
	}
	return "80"
}

func webDavList(ctx context.Context, endpoint, username, password string) ([]webDavItem, error) {
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		origin := via[0].URL
		if len(via) > 6 || req.URL.User != nil || !strings.EqualFold(req.URL.Host, origin.Host) || req.URL.Scheme != origin.Scheme || req.Method != "PROPFIND" {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	for attempt := 0; ; attempt++ {
		request, err := http.NewRequestWithContext(ctx, "PROPFIND", endpoint, strings.NewReader(webDavPropfindBody))
		if err != nil {
			return nil, err
		}
		request.Header.Set("Content-Type", "application/xml; charset=utf-8")
		request.Header.Set("Depth", "1")
		request.Header.Set("Accept", "application/xml, text/xml, */*")
		request.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(username+":"+password)))
		response, err := client.Do(request)
		if err != nil {
			return nil, err
		}
		if response.StatusCode == http.StatusTooManyRequests {
			delay := webDavRetryDelay(response.Header.Get("Retry-After"))
			response.Body.Close()
			if attempt >= 1 {
				return nil, errors.New("http 429")
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, (16<<20)+1))
		response.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		switch {
		case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
			return nil, fmt.Errorf("WebDAV 认证失败（HTTP %d）", response.StatusCode)
		case response.StatusCode >= 200 && response.StatusCode < 300:
			if len(body) > 16<<20 {
				return nil, errors.New("WebDAV 目录响应过大")
			}
			text := decodeWebDavBody(body, response.Header.Get("Content-Type"))
			decoder := xml.NewDecoder(strings.NewReader(text))
			decoder.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
			var root struct {
				XMLName xml.Name `xml:"multistatus"`
			}
			if decoder.Decode(&root) != nil {
				return nil, errors.New("WebDAV 目录响应不完整")
			}
			return parseDavEntries(text, endpoint), nil
		default:
			return nil, fmt.Errorf("PROPFIND 失败（HTTP %d）", response.StatusCode)
		}
	}
}

func webDavRetryDelay(value string) time.Duration {
	const defaultDelay = time.Second
	const maxDelay = 8 * time.Second
	value = strings.TrimSpace(value)
	if value == "" {
		return defaultDelay
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		delay := time.Duration(seconds) * time.Second
		if delay < 0 {
			return 0
		}
		return min(delay, maxDelay)
	}
	if when, err := http.ParseTime(value); err == nil {
		delay := time.Until(when)
		if delay < 0 {
			return 0
		}
		return min(delay, maxDelay)
	}
	return defaultDelay
}

func parseWebDavPropfind(body []byte, contentType, requestURL string) []webDavItem {
	return parseDavEntries(decodeWebDavBody(body, contentType), requestURL)
}
func parseDavEntries(text, requestURL string) []webDavItem {
	baseURL, err := url.Parse(strings.TrimSuffix(requestURL, "/") + "/")
	if err != nil {
		return nil
	}
	var items []webDavItem
	for _, block := range webDavResponseBlock.FindAllStringSubmatch(text, -1) {
		inner := block[1]
		hrefMatch := webDavHrefValue.FindStringSubmatch(inner)
		if hrefMatch == nil {
			continue
		}
		rawHref := strings.TrimSpace(html.UnescapeString(strings.TrimSpace(hrefMatch[1])))
		if item, ok := resolveDavItem(baseURL, rawHref, webDavCollectionTag.MatchString(inner)); ok {
			items = append(items, item)
		}
	}
	return items
}

func resolveDavItem(base *url.URL, href string, dir bool) (webDavItem, bool) {
	ref, err := url.Parse(href)
	if err != nil || ref.User != nil || ref.RawQuery != "" || ref.ForceQuery || ref.Fragment != "" || ref.Opaque != "" || ref.Path == "" || strings.ContainsAny(ref.Path, "\\\x00") {
		return webDavItem{}, false
	}
	if _, err := checkedWebDavPath(ref.Path); err != nil {
		return webDavItem{}, false
	}
	resolved := base.ResolveReference(ref)
	path := strings.TrimSuffix(resolved.Path, "/")
	if path == strings.TrimSuffix(base.Path, "/") {
		return webDavItem{}, false
	}
	name := path[strings.LastIndex(path, "/")+1:]
	// 旧安卓扫描器按表单语义解码加号。仅用于匹配历史编号，绝不拿来发请求。
	decoded, _ := url.QueryUnescape(href)
	legacy := decoded
	switch {
	case strings.HasPrefix(decoded, "/"):
		legacy = base.Scheme + "://" + base.Host + decoded
	case !strings.HasPrefix(decoded, "http://") && !strings.HasPrefix(decoded, "https://"):
		legacy = strings.TrimRight(base.String(), "/") + "/" + decoded
	}
	return webDavItem{Name: name, URL: resolved.String(), LegacyURL: legacy, IsDirectory: dir}, name != ""
}

func decodeWebDavBody(body []byte, contentType string) string {
	if len(body) == 0 {
		return ""
	}
	if match := webDavCharset.FindStringSubmatch(contentType); match != nil {
		if decoded, ok := decodeWebDavCharset(body, match[1]); ok {
			return decoded
		}
	}
	utf8Text := string(body)
	if match := webDavXMLEncoding.FindStringSubmatch(utf8Text); match != nil {
		if decoded, ok := decodeWebDavCharset(body, strings.Trim(match[1], "'\"")); ok {
			return decoded
		}
	}
	if utf8.Valid(body) {
		return utf8Text
	}
	if decoded, err := io.ReadAll(transform.NewReader(bytes.NewReader(body), simplifiedchinese.GBK.NewDecoder())); err == nil {
		return string(decoded)
	}
	return utf8Text
}

func decodeWebDavCharset(body []byte, name string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "utf-8", "utf8":
		return string(body), true
	case "gbk", "gb2312", "gb18030":
		decoded, err := io.ReadAll(transform.NewReader(bytes.NewReader(body), simplifiedchinese.GBK.NewDecoder()))
		return string(decoded), err == nil
	}
	return "", false
}
