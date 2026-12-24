package metadata

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf16"
)

const WebDavPathsPrefix = "muses:webdav-paths:v1:"

func DecodeWebDavSourcePaths(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	if !strings.HasPrefix(raw, WebDavPathsPrefix) {
		return []string{raw}
	}
	var paths []string
	if err := json.Unmarshal([]byte(strings.TrimPrefix(raw, WebDavPathsPrefix)), &paths); err != nil {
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
func NormalizeWebDavPath(value string) string {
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

var reservedDevice = regexp.MustCompile("^(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])$")

func fileBase(artist, title string) string {
	if strings.TrimSpace(artist) != "" {
		title = artist + " - " + title
	}
	s := strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune("<>:\"/\\|?*", r) {
			return '_'
		}
		return r
	}, title)
	s = strings.Trim(strings.TrimSpace(s), ".")
	units := 0
	for i, r := range s {
		units += utf16.RuneLen(r)
		if units > 120 || i+len(string(r)) > 240 {
			s = s[:i]
			break
		}
	}
	s = strings.TrimRight(s, ". ")
	if strings.TrimSpace(s) == "" {
		return "歌曲"
	}
	name, _, _ := strings.Cut(s, ".")
	if reservedDevice.MatchString(strings.ToUpper(name)) {
		return "_" + s
	}
	return s
}
func destination(m object) any {
	sources := list(m, "sources")
	switch m["cmd"] {
	case "name":
		return fileBase(val(m, "artist"), val(m, "title"))
	case "paths":
		return append([]string{}, DecodeWebDavSourcePaths(val(m, "path"))...)
	case "url":
		path := NormalizeWebDavPath(val(m, "path"))
		parts := strings.Split(path, "/")
		for i, s := range parts {
			parts[i] = strings.NewReplacer("+", "%20", "%2A", "*", "~", "%7E").Replace(url.QueryEscape(s))
		}
		return strings.TrimRight(str(m, "server"), "/") + strings.Join(parts, "/")
	case "effective":
		for _, k := range []string{"preferred", "configured"} {
			t := obj(m, k)
			if t["kind"] == "DEVICE" {
				return t
			}
			for _, s := range sources {
				if t != nil && t["sourceId"] == get(s, "id") && t["kind"] == get(s, "type") {
					return t
				}
			}
		}
		return object{}
	case "target":
		key := val(m, "key")
		if key == "DEVICE::" {
			return object{}
		}
		for _, s := range sources {
			kind, id, label := val(s, "type"), val(s, "id"), val(s, "name")
			path, ok := strings.CutPrefix(key, kind+":"+id+":")
			if !ok {
				continue
			}
			switch kind {
			case "LOCAL":
				if strings.TrimSpace(path) == "" || path != val(s, "path") {
					continue
				}
			case "WEBDAV":
				dirs := DecodeWebDavSourcePaths(val(s, "path"))
				if len(dirs) == 0 {
					dirs = []string{"/"}
				}
				found := false
				for _, d := range dirs {
					if d == path {
						found = true
						break
					}
				}
				if !found {
					continue
				}
				if len(dirs) > 1 {
					label += " · " + path
				}
			default:
				continue
			}
			return object{"kind": kind, "sourceId": id, "directory": path, "label": label}
		}
	}
	return nil
}
