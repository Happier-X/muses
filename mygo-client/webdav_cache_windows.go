package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

var davSuffix = regexp.MustCompile(`^[a-z0-9]{1,8}$`)
var davCacheMu sync.Mutex

type davCache struct{ dir, file, meta string }

func cacheForDAV(address string) davCache {
	dir := filepath.Join(localCacheDirectory(), "webdav-cache")
	name := fmt.Sprintf("%x", sha256.Sum256([]byte(address)))
	suffix := "audio"
	if i := strings.LastIndexByte(address, '.'); i > strings.LastIndexByte(address, '/') {
		ext := strings.ToLower(address[i+1:])
		if davSuffix.MatchString(ext) && ext != "meta" && ext != "tmp" && ext != "partial" {
			suffix = ext
		}
	}
	return davCache{dir, filepath.Join(dir, name+"."+suffix), filepath.Join(dir, name+".meta")}
}

func (c davCache) limit() int64 {
	const maxSize = 500 << 20
	path, err := windows.UTF16PtrFromString(c.dir)
	var available uint64
	if err != nil || windows.GetDiskFreeSpaceEx(path, &available, nil, nil) != nil || available == 0 {
		return maxSize
	}
	return min(maxSize, max(128<<20, int64(available/4)))
}

func (c davCache) metadata() (string, string, int64) {
	b, _ := os.ReadFile(c.meta)
	fields := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	if len(fields) < 2 {
		return "", "", 0
	}
	var last int64
	if len(fields) > 2 {
		last, _ = strconv.ParseInt(fields[2], 10, 64)
	}
	return fields[0], fields[1], last
}

func (c davCache) touch(tag, modified string) error {
	f, err := os.CreateTemp(c.dir, "meta-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = fmt.Fprintf(f, "%s\n%s\n%d", tag, modified, time.Now().UnixMilli())
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), c.meta)
}

func (c davCache) trim(limit int64) {
	entries, _ := os.ReadDir(c.dir)
	type cached struct {
		item       davCache
		size, last int64
	}
	var files []cached
	var total int64
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		stem := strings.TrimSuffix(e.Name(), ext)
		if e.IsDir() || len(stem) != 64 || ext == ".meta" || ext == ".partial" || ext == ".tmp" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		file := filepath.Join(c.dir, e.Name())
		total += info.Size()
		if file == c.file {
			continue
		}
		item := davCache{c.dir, file, filepath.Join(c.dir, stem+".meta")}
		_, _, last := item.metadata()
		files = append(files, cached{item, info.Size(), last})
	}
	slices.SortFunc(files, func(a, b cached) int { return cmp.Compare(a.last, b.last) })
	for _, v := range files {
		if total <= limit {
			break
		}
		if os.Remove(v.item.file) == nil {
			total -= v.size
			os.Remove(v.item.meta)
		}
	}
}

// 完整响应才可提交，缓存失败不应影响正在播放的音频。
func (c davCache) copy(ctx context.Context, w io.Writer, res *http.Response) {
	n := res.ContentLength
	complete := res.StatusCode == 200 || res.StatusCode == 206 && res.Header.Get("Content-Range") == fmt.Sprintf("bytes 0-%d/%d", n-1, n)
	if !complete || n <= 0 || os.MkdirAll(c.dir, 0700) != nil || n > c.limit() {
		_, _ = io.Copy(w, res.Body)
		return
	}
	f, err := os.CreateTemp(c.dir, "stream-*.partial")
	if err != nil {
		_, _ = io.Copy(w, res.Body)
		return
	}
	defer os.Remove(f.Name())
	mirror := &davMirror{output: w, file: f}
	copied, err := io.Copy(mirror, res.Body)
	if f.Close() != nil || err != nil || mirror.failed || copied != n || ctx.Err() != nil {
		return
	}
	davCacheMu.Lock()
	defer davCacheMu.Unlock()
	if ctx.Err() != nil {
		return
	}
	os.Remove(c.meta)
	if os.Rename(f.Name(), c.file) != nil {
		return
	}
	if c.touch(res.Header.Get("ETag"), res.Header.Get("Last-Modified")) != nil {
		os.Remove(c.file)
		return
	}
	c.trim(c.limit())
}

type davMirror struct {
	output io.Writer
	file   *os.File
	failed bool
}

func (m *davMirror) Write(b []byte) (int, error) {
	n, err := m.output.Write(b)
	if err == nil && !m.failed {
		_, writeErr := m.file.Write(b[:n])
		m.failed = writeErr != nil
	}
	return n, err
}

// 与缓存写入共用锁，名称来自 cacheForDAV，调用方不能传入本地文件路径。
func (c davCache) invalidate() bool {
	davCacheMu.Lock()
	defer davCacheMu.Unlock()
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return os.IsNotExist(err)
	}
	prefix := strings.TrimSuffix(filepath.Base(c.meta), "meta")
	ok := true
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			if err := os.Remove(filepath.Join(c.dir, e.Name())); err != nil && !os.IsNotExist(err) {
				ok = false
			}
		}
	}
	return ok
}
