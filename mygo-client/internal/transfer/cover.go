package transfer

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"muses/mygo-client/internal/contract"
)

const CoverLimit = contract.CoverLimit
const coverFile = ".muses-cover.tmp"

// 原生写标签和宿主回退共用候选顺序及总预算。回调在响应关闭前消费数据。
func WithRemoteCover(ctx context.Context, urls []string, accept func(io.Reader, int64) bool) bool {
	if len(urls) > 2 {
		return false
	}
	deadline := time.Now().Add(8 * time.Second)
	for i, uri := range urls {
		if ctx.Err() != nil || !strings.HasPrefix(uri, "https://") && !strings.HasPrefix(uri, "http://") {
			continue
		}
		attempt, cancel := context.WithTimeout(ctx, time.Until(deadline)/time.Duration(len(urls)-i))
		ok := ReadRemoteCover(attempt, uri, accept)
		cancel()
		if ok {
			return true
		}
	}
	return false
}

func ReadRemoteCover(ctx context.Context, uri string, accept func(io.Reader, int64) bool) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, uri, nil)
	if err != nil || req.URL.User != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300 && resp.ContentLength != 0 &&
		resp.ContentLength <= CoverLimit && accept(io.LimitReader(resp.Body, CoverLimit+1), resp.ContentLength)
}

// 宿主标签库需要原始字节。流式落到任务私有目录，避免通过 JSON 传递整张封面。
func stageCover(ctx context.Context, base string, r command) string {
	dir, err := OpenTaskFolder(base, r.Task)
	if err != nil {
		return ""
	}
	defer dir.Close()
	if !removeCacheFile(dir, coverFile) {
		return ""
	}
	if WithRemoteCover(ctx, r.Covers, func(body io.Reader, size int64) bool {
		reader := bufio.NewReader(body)
		header, _ := reader.Peek(12)
		if !contract.HasCoverHeader(header) {
			return false
		}
		f, err := dir.OpenFile(coverFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return false
		}
		n, err := io.Copy(f, reader)
		if f.Close() == nil && err == nil && ctx.Err() == nil && n > 0 && n <= CoverLimit && (size < 0 || n == size) {
			return true
		}
		dir.Remove(coverFile)
		return false
	}) {
		return coverFile
	}
	return ""
}
