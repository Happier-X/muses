package updater

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (s *Service) path(r release) string { return filepath.Join(s.config.Directory, r.Name) }

func verify(ctx context.Context, path string, r release) bool {
	if !r.verified() {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || (r.Size > 0 && info.Size() != r.Size) {
		return false
	}
	hash := sha256.New()
	_, err = io.Copy(hash, contextReader{ctx, file})
	return err == nil && strings.EqualFold(fmt.Sprintf("sha256:%x", hash.Sum(nil)), r.Digest)
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

var errInvalidPackage = errors.New("安装包校验失败")

func (s *Service) download(ctx context.Context, r release, reset bool, progress func(int64, int64, int64)) error {
	if filepath.Base(r.Name) != r.Name || r.Name == "" || !r.verified() {
		return errors.New("安装包元数据无效")
	}
	dest := s.path(r)
	part := dest + "." + strings.ToLower(r.Digest[7:23]) + ".part"
	if reset {
		for _, path := range []string{dest, part} {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	if verify(ctx, dest, r) {
		size := fileSize(dest)
		progress(size, size, 0)
		return nil
	}
	finish := func() error {
		if !verify(ctx, part, r) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := os.Remove(part); err != nil {
				return err
			}
			return errInvalidPackage
		}
		if err := os.Rename(part, dest); err != nil {
			return err
		}
		info, err := os.Stat(dest)
		if err == nil {
			progress(info.Size(), info.Size(), 0)
		}
		return err
	}
	if r.Size > 0 && fileSize(part) >= r.Size {
		if err := finish(); !errors.Is(err, errInvalidPackage) {
			return err
		}
	}
	var last error
	for _, source := range s.rankedSources(ctx, r.URL) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		parsed, _ := url.Parse(source)
		s.logger.Printf("尝试更新源 %s", parsed.Host)
		attempt := func() error {
			request, cancel := context.WithTimeout(ctx, transferTimeout)
			defer cancel()
			if err := s.transfer(request, source, part, r.Size, progress); err != nil {
				return err
			}
			return finish()
		}
		last = attempt()
		if source == r.URL && errors.Is(last, errInvalidPackage) {
			last = attempt()
		}
		if last == nil {
			s.logger.Printf("更新包校验通过 %s", r.Tag)
			return nil
		}
		s.logger.Printf("更新源 %s 下载失败：%T", parsed.Host, last)
	}
	return fmt.Errorf("所有更新下载源均失败：%w", last)
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return 0
	}
	return info.Size()
}

func (s *Service) transfer(ctx context.Context, source, part string, expected int64, progress func(int64, int64, int64)) error {
	start := fileSize(part)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return err
	}
	if start > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", start))
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	total := expected
	switch resp.StatusCode {
	case http.StatusOK:
		start = 0
		if total <= 0 {
			total = resp.ContentLength
		}
	case http.StatusPartialContent:
		var first, last, length int64
		if n, _ := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%d", &first, &last, &length); n != 3 || first != start || last < first || length <= last || (expected > 0 && expected != length) {
			return errors.New("无效的续传范围")
		}
		flags = os.O_WRONLY | os.O_CREATE | os.O_APPEND
		total = length
	default:
		return fmt.Errorf("下载响应 HTTP %d", resp.StatusCode)
	}
	file, err := os.OpenFile(part, flags, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	buffer := make([]byte, 64<<10)
	bytes := start
	began := time.Now()
	for {
		// 对单次无数据等待设上限，同时保留总时限和用户取消。
		timer := time.AfterFunc(20*time.Second, cancel)
		n, readErr := resp.Body.Read(buffer)
		timer.Stop()
		if n > 0 {
			bytes += int64(n)
			if total > 0 && bytes > total {
				return errors.New("下载大小超出发布信息")
			}
			if _, err := file.Write(buffer[:n]); err != nil {
				return err
			}
			var speed int64
			if elapsed := time.Since(began); elapsed >= 250*time.Millisecond {
				speed = int64(float64(bytes-start) / elapsed.Seconds())
			}
			progress(bytes, total, speed)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if bytes == 0 || (total > 0 && bytes != total) {
		return io.ErrUnexpectedEOF
	}
	return file.Close()
}
