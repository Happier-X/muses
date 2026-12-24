package metadata

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

const headLimit = 4 << 20
const initialHead = 64 << 10

var tagLock sync.Mutex
var stagingName = regexp.MustCompile(`^probe-?[0-9]+\.tmp$`)

func requiredHeader(root *os.Root, name string) int64 {
	f, e := root.Open(name)
	if e != nil {
		return 0
	}
	defer f.Close()
	var b [10]byte
	if _, e = io.ReadFull(f, b[:]); e != nil || string(b[:3]) != "ID3" {
		return 0
	}
	size := int64(0)
	for _, c := range b[6:] {
		size = size<<7 | int64(c&127)
	}
	return size + 10
}

type tagRequest struct {
	URL, Cmd, File, ETag, Modified, Length, Extension, Revision string
	Full                                                        bool
}

func (r tagRequest) name() string {
	ext := strings.ToLower(r.Extension)
	if !strings.HasPrefix(r.URL, "content://") {
		ext = ""
		if u, e := url.Parse(r.URL); e == nil {
			ext = strings.ToLower(strings.TrimPrefix(filepath.Ext(u.Path), "."))
		}
	}
	if !extensionPattern.MatchString(ext) {
		ext = "tmp"
	}
	return "tag-" + fingerprint(r.URL) + "." + ext
}

// 只有成功完成的临时文件能成为缓存；缺少版本信息时每次重新读取。
func (r tagRequest) perform(root *os.Root) (object, error) {
	key := "tag-" + fingerprint(r.URL)
	name, meta := r.name(), key+".revision"
	content := strings.HasPrefix(r.URL, "content://")
	revision := r.Revision
	if !content {
		revision = r.ETag
		if strings.TrimSpace(revision) == "" {
			revision = ""
			if strings.TrimSpace(r.Modified) != "" {
				revision = r.Modified + ":" + r.Length
			}
		}
	}
	out := object{"name": name, "revision": revision, "end": initialHead - 1}
	if content {
		delete(out, "end")
	}
	switch r.Cmd {
	case "invalidate":
		entries, e := os.ReadDir(root.Name())
		if e != nil {
			return nil, e
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), key+".") && !entry.IsDir() {
				if e = erase(root, entry.Name()); e != nil {
					return nil, e
				}
			}
		}
	case "check":
		if revision != "" {
			b, e := root.ReadFile(meta)
			stat, err := root.Lstat(name)
			out["hit"] = e == nil && err == nil && string(b) == revision && stat.Mode().IsRegular() && stat.Size() > 0 && (content || stat.Size() >= requiredHeader(root, name))
		}
	case "commit":
		if !stagingName.MatchString(r.File) {
			return nil, fmt.Errorf("临时文件名无效")
		}
		stat, e := root.Lstat(r.File)
		if e != nil || !stat.Mode().IsRegular() || stat.Size() == 0 {
			return nil, fmt.Errorf("标签数据为空")
		}
		if !content && !r.Full {
			n := requiredHeader(root, r.File)
			if n > stat.Size() && n <= headLimit {
				out["end"] = n - 1
				out["expand"] = true
				return out, nil
			}
		}
		if e = erase(root, meta); e != nil {
			return nil, e
		}
		if e = root.Rename(r.File, name); e != nil {
			return nil, e
		}
		if e = atomicText(root, meta, revision); e != nil {
			return nil, e
		}
		out["hit"] = true
	default:
		return nil, fmt.Errorf("未知缓存操作")
	}
	return out, nil
}
func TagCache(data []byte, base string) []byte {
	var r tagRequest
	bad := []byte("null")
	if json.Unmarshal(data, &r) != nil || !filepath.IsAbs(base) || r.URL == "" {
		return bad
	}
	tagLock.Lock()
	defer tagLock.Unlock()
	if os.MkdirAll(base, 0700) != nil {
		return bad
	}
	root, e := os.OpenRoot(base)
	if e != nil {
		return bad
	}
	defer root.Close()
	out, e := r.perform(root)
	if e != nil {
		return bad
	}
	b, _ := json.Marshal(out)
	return b
}
