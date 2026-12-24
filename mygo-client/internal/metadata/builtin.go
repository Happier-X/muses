package metadata

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var lxDirectory = regexp.MustCompile(`^V[0-9]{6}$`)
var lxVersion = regexp.MustCompile(`\s*v?[0-9]+(?:\.[0-9]+)*`)

func builtin(m object) any {
	switch m["cmd"] {
	case "wait":
		now, _ := strconv.ParseInt(val(m, "now"), 10, 64)
		success, _ := strconv.ParseInt(val(m, "success"), 10, 64)
		attempt, _ := strconv.ParseInt(val(m, "attempt"), 10, 64)
		if success > 0 && now >= success && now-success < 7*86400000 {
			return true
		}
		if attempt > success && now >= attempt && now-attempt < 86400000 {
			return false
		}
	case "latest":
		latest := ""
		for _, item := range list(m, "items") {
			name := val(item, "name")
			if val(item, "type") == "dir" && lxDirectory.MatchString(name) && name > latest {
				latest = name
			}
		}
		if latest != "" {
			return latest
		}
	case "urls":
		urls := []string{}
		for _, item := range list(m, "items") {
			u := val(item, "download_url")
			if val(item, "type") == "file" && strings.HasSuffix(val(item, "name"), ".js") && strings.HasPrefix(u, "https://raw.githubusercontent.com/guoyue2010/lxmusic-/") {
				urls = append(urls, u)
			}
		}
		return urls
	case "identity":
		name := lxVersion.ReplaceAllString(strings.ToLower(val(m, "name")), "")
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsNumber(r) {
				return r
			}
			return -1
		}, name)
	case "sanitize":
		code := val(m, "source")
		if m["id"] != "builtin-xigua" {
			if strings.Contains(code, "卡密") {
				return nil
			}
			return code
		}
		lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(code, "\r\n", "\n"), "\r", "\n"), "\n")
		enabled, key := false, false
		for i, line := range lines {
			switch {
			case strings.HasPrefix(strings.TrimSpace(line), "var HYW_ENABLE ="):
				lines[i] = "var HYW_ENABLE = false;"
				enabled = true
			case strings.HasPrefix(strings.TrimSpace(line), "var HYW_CARD_KEY ="):
				lines[i] = "var HYW_CARD_KEY = '';"
				key = true
			}
		}
		if enabled && key {
			return strings.Join(lines, "\n")
		}
	}
	return nil
}
