package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync/atomic"
	"time"
)

type davStream struct {
	address, auth, token string
	client               *http.Client
	server               *http.Server
	status               atomic.Int32
	cache                davCache
	cached               string
}

func webDavPlayback(ctx context.Context, row songRow) (playbackSourceResult, error) {
	var result playbackSourceResult
	davCredentials.RLock()
	defer davCredentials.RUnlock()
	session, err := desktopDAV(ctx, row)
	if err != nil {
		return result, err
	}
	track := songFromRow(row)
	result.Song, result.SourceType, result.stream = &track, "WEBDAV", session
	if session.validated(ctx) {
		session.cached = session.cache.file
		result.Location.Kind, result.Location.Path = "file", session.cached
		return result, nil
	}
	if ctx.Err() != nil {
		return playbackSourceResult{}, ctx.Err()
	}
	result.Location.Kind = "http"
	result.Location.URL, err = session.open()
	return result, err
}

func newDAVStream(address, user string, password []byte) *davStream {
	origin, _ := url.Parse(address)
	client := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: 15 * time.Second}).DialContext, TLSHandshakeTimeout: 15 * time.Second, ResponseHeaderTimeout: 30 * time.Second, IdleConnTimeout: 30 * time.Second, DisableCompression: true},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 6 || req.URL.User != nil || !strings.EqualFold(req.URL.Host, origin.Host) || req.URL.Scheme != origin.Scheme {
				return http.ErrUseLastResponse
			}
			return nil
		}}
	raw := append([]byte(user+":"), password...)
	defer clear(raw)
	return &davStream{client: client, address: address, auth: "Basic " + base64.StdEncoding.EncodeToString(raw), token: "/audio/" + rand.Text(), cache: cacheForDAV(address)}
}

func (s *davStream) request(ctx context.Context, method, byteRange, validator string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, s.address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", s.auth)
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	if validator != "" {
		req.Header.Set("If-Range", validator)
	}
	return s.client.Do(req)
}

func (s *davStream) validated(ctx context.Context) bool {
	info, err := os.Stat(s.cache.file)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return false
	}
	probe, stop := context.WithTimeout(ctx, 8*time.Second)
	defer stop()
	res, err := s.request(probe, http.MethodHead, "", "")
	if err != nil {
		return ctx.Err() == nil
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return false
	}
	davCacheMu.Lock()
	defer davCacheMu.Unlock()
	tag, modified, _ := s.cache.metadata()
	current := res.Header.Get("ETag")
	ok := current != "" && current == tag || current == "" && modified != "" && res.Header.Get("Last-Modified") == modified && res.ContentLength == info.Size()
	if ok {
		_ = s.cache.touch(tag, modified)
	}
	return ok
}

// 解码器仅收到随机的本机地址，账号和口令不进入命令行。
func (s *davStream) open() (string, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	s.server = &http.Server{Handler: http.HandlerFunc(s.serve), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second}
	go s.server.Serve(listener)
	return "http://" + listener.Addr().String() + s.token, nil
}

func (s *davStream) close() {
	if s == nil {
		return
	}
	if s.server != nil {
		s.server.Close()
	}
	s.client.CloseIdleConnections()
}

func (s *davStream) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != s.token {
		http.NotFound(w, r)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		w.WriteHeader(405)
		return
	}
	ctx, stop := context.WithCancel(r.Context())
	defer stop()
	res, err := s.request(ctx, r.Method, r.Header.Get("Range"), r.Header.Get("If-Range"))
	if err != nil {
		w.WriteHeader(502)
		return
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		s.status.Store(int32(res.StatusCode))
	}
	for _, key := range []string{"Content-Type", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if value := res.Header.Get(key); value != "" {
			w.Header().Set(key, value)
		}
	}
	if res.StatusCode >= 300 {
		w.WriteHeader(res.StatusCode)
		return
	}
	if res.ContentLength >= 0 {
		w.Header().Set("Content-Length", fmt.Sprint(res.ContentLength))
	}
	w.WriteHeader(res.StatusCode)
	if r.Method == "HEAD" {
		return
	}
	s.status.Store(0)
	s.cache.copy(ctx, w, res)
}

func (s *davStream) tagFile(ctx context.Context) (string, func()) {
	noop := func() {}
	if s.cached != "" {
		return s.cached, noop
	}
	fetch := func(limit int64) []byte {
		request, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		res, err := s.request(request, "GET", fmt.Sprintf("bytes=0-%d", limit-1), "")
		if err != nil {
			return nil
		}
		defer res.Body.Close()
		if res.StatusCode != 200 && res.StatusCode != 206 {
			return nil
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, limit))
		if err != nil {
			return nil
		}
		return data
	}
	data := fetch(64 << 10)
	if len(data) >= 10 && string(data[:3]) == "ID3" {
		var size int64
		for _, v := range data[6:10] {
			size = size<<7 | int64(v&127)
		}
		size += 10
		if size > int64(len(data)) && size <= 4<<20 {
			data = fetch(size)
		}
	}
	if len(data) == 0 {
		return "", noop
	}
	u, _ := url.Parse(s.address)
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(u.Path), "."))
	if !davSuffix.MatchString(ext) {
		ext = "mp3"
	}
	f, err := os.CreateTemp("", "muses-tag-*."+ext)
	if err != nil {
		return "", noop
	}
	remove := func() { os.Remove(f.Name()) }
	_, err = f.Write(data)
	if f.Close() != nil || err != nil {
		remove()
		return "", noop
	}
	return f.Name(), remove
}

func desktopDAV(ctx context.Context, row songRow) (*davStream, error) {
	settings, err := loadWebDavSettings(ctx, row.SourceID)
	if err != nil {
		return nil, err
	}
	root, err := validateWebDavURL(settings.URL)
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimRight(root.String(), "/")
	relative, ok := strings.CutPrefix(row.Path, prefix+"/")
	if _, pathErr := checkedWebDavPath(relative); !ok || pathErr != nil || strings.ContainsAny(relative, "\\\x00") {
		return nil, errors.New("歌曲地址不属于当前 WebDAV 音源")
	}
	if settings.Username == "" || strings.Contains(settings.Username, ":") {
		return nil, errors.New(playbackWebDAVAuth)
	}
	password, err := sourcePassword(settings.ID)
	if err != nil {
		return nil, err
	}
	defer clear(password)
	session := newDAVStream(buildWebDavURL(prefix, relative), settings.Username, password)
	session.cache = cacheForDAV(row.Path)
	return session, nil
}
