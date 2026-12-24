package metadata

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var cacheLock sync.Mutex
var extensionPattern = regexp.MustCompile(`^[a-z0-9]{1,8}$`)
var stagedName = regexp.MustCompile(`^dav-[0-9]+\.tmp$`)

const cacheLimit = 500 << 20

func audioName(uri string) string {
	ext := "audio"
	if u, err := url.Parse(uri); err == nil {
		if suffix := strings.ToLower(strings.TrimPrefix(filepath.Ext(u.Path), ".")); extensionPattern.MatchString(suffix) && suffix != "meta" {
			ext = suffix
		}
	}
	return fingerprint(uri) + "." + ext
}
func metaLines(root *os.Root, name string) []string {
	b, _ := root.ReadFile(name)
	return append(strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), "", "", "")
}
func cacheUsage(root *os.Root, cmd string) int64 {
	entries, _ := os.ReadDir(root.Name())
	type file struct {
		name, meta   string
		size, access int64
	}
	var files []file
	var total int64
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		name := e.Name()
		if cmd == "clear" {
			if !stagedName.MatchString(name) {
				root.Remove(name)
			}
			continue
		}
		ext := filepath.Ext(name)
		if ext == ".meta" || ext == ".tmp" || ext == ".partial" {
			continue
		}
		total += info.Size()
		if cmd == "put" {
			meta := strings.TrimSuffix(name, ext) + ".meta"
			last, _ := strconv.ParseInt(metaLines(root, meta)[2], 10, 64)
			files = append(files, file{name, meta, info.Size(), last})
		}
	}
	if total > cacheLimit && cmd == "put" {
		sort.SliceStable(files, func(i, j int) bool { return files[i].access < files[j].access })
		for _, f := range files {
			if total <= cacheLimit {
				break
			}
			if root.Remove(f.name) == nil {
				total -= f.size
				root.Remove(f.meta)
			}
		}
	}
	return total
}
func AudioCache(data []byte, base string) []byte {
	var r struct{ Cmd, URL, File, ETag, Modified string }
	bad := []byte("null")
	if !filepath.IsAbs(base) || json.Unmarshal(data, &r) != nil {
		return bad
	}
	cacheLock.Lock()
	defer cacheLock.Unlock()
	if os.MkdirAll(base, 0700) != nil {
		return bad
	}
	root, e := os.OpenRoot(base)
	if e != nil {
		return bad
	}
	defer root.Close()
	var result any
	name, meta := audioName(r.URL), fingerprint(r.URL)+".meta"
	now := strconv.FormatInt(time.Now().UnixMilli(), 10)
	switch r.Cmd {
	case "limit":
		result = cacheLimit
	case "size", "clear":
		result = cacheUsage(root, r.Cmd)
	case "meta", "get":
		lines := metaLines(root, meta)
		if r.Cmd == "meta" {
			if !present(root, meta) {
				return bad
			}
			result = lines[:2]
		} else {
			stat, err := root.Lstat(name)
			if err != nil || !stat.Mode().IsRegular() || stat.Size() == 0 || strings.HasSuffix(name, ".partial") || strings.HasSuffix(name, ".tmp") {
				return bad
			}
			lines[2] = now
			atomicText(root, meta, strings.Join(lines[:3], "\n"))
			result = name
		}
	case "put":
		if !stagedName.MatchString(r.File) {
			return bad
		}
		stat, err := root.Lstat(r.File)
		if err != nil || !stat.Mode().IsRegular() || stat.Size() < 1 || root.Rename(r.File, name) != nil {
			return bad
		}
		if err := atomicText(root, meta, strings.Join([]string{r.ETag, r.Modified, now}, "\n")); err != nil {
			erase(root, meta)
			return bad
		}
		result = cacheUsage(root, "put")
	}
	b, _ := json.Marshal(result)
	return b
}
