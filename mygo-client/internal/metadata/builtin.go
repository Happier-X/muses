package metadata

import (
	"regexp"
	"strings"
	"unicode"
)

var lxDirectory = regexp.MustCompile(`^V[0-9]{6}$`)
var lxVersion = regexp.MustCompile(`\s*v?[0-9]+(?:\.[0-9]+)*`)

type updateEntry struct {
	Name, Type  string
	DownloadURL string `json:"download_url"`
}

func latestDirectory(items []updateEntry) string {
	latest := ""
	for _, item := range items {
		if item.Type == "dir" && lxDirectory.MatchString(item.Name) && item.Name > latest {
			latest = item.Name
		}
	}
	return latest
}

func updateURLs(items []updateEntry) []string {
	var urls []string
	for _, item := range items {
		if item.Type == "file" && strings.HasSuffix(item.Name, ".js") && strings.HasPrefix(item.DownloadURL, "https://raw.githubusercontent.com/guoyue2010/lxmusic-/") {
			urls = append(urls, item.DownloadURL)
		}
	}
	return urls
}

func scriptIdentity(source string) string {
	name := lxVersion.ReplaceAllString(strings.ToLower(LXMeta(source)["name"]), "")
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return r
		}
		return -1
	}, name)
}

func sanitizeBuiltin(id, code string) (string, bool) {
	if id != "builtin-xigua" {
		return code, !strings.Contains(code, "卡密")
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
	if !enabled || !key {
		return "", false
	}
	return strings.Join(lines, "\n"), true
}
