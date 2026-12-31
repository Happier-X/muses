package transfer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"muses/mygo-client/internal/contract"
)

type uploadOptions struct {
	Name, Authorization string
	Recover             bool
	ConfirmMS, CommitMS int64
}
type uploadState struct {
	Message, Location, Probe string   `json:",omitempty"`
	Skipped, Expired         bool     `json:",omitempty"`
	Warnings                 []string `json:",omitempty"`
}

var davClient = func() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Protocols = new(http.Protocols)
	tr.Protocols.SetHTTP1(true)
	return &http.Client{Transport: tr, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		first := via[0]
		if len(via) > 5 || next.URL.Scheme != first.URL.Scheme || !strings.EqualFold(next.URL.Host, first.URL.Host) || next.URL.User != nil || next.Method != first.Method {
			return http.ErrUseLastResponse
		}
		return nil
	}}
}()

type remote struct{ uri, tag, date string }
type uploader struct {
	incoming *contract.DownloadAudioQuality
	*job
	uploadOptions
	root *os.Root
	path string
	size int64
}

func (u *uploader) message(v string) { u.mu.Lock(); u.state.Message = v; u.mu.Unlock() }
func (u *uploader) warn(v string) {
	u.mu.Lock()
	u.state.Warnings = append(u.state.Warnings, v)
	u.mu.Unlock()
}
func (u *uploader) send(ctx context.Context, method string, r remote, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, r.uri, body)
	if err != nil {
		return nil, errors.New("WebDAV 地址无效")
	}
	req.Header.Set("Authorization", u.Authorization)
	req.Header.Set("Accept-Encoding", "identity")
	if method == "PUT" || method == "DELETE" {
		if r.tag != "" {
			req.Header.Set("If-Match", r.tag)
		}
		if r.date != "" {
			req.Header.Set("If-Unmodified-Since", r.date)
		}
		if method == "PUT" {
			if r.tag == "" && r.date == "" {
				req.Header.Set("If-None-Match", "*")
			}
			req.Header.Set("Content-Type", "application/octet-stream")
			req.ContentLength = u.size
			// 仅同源且保持 PUT 的跳转可重放，重放不重复计入进度。
			req.GetBody = func() (io.ReadCloser, error) { return u.root.Open(u.path) }
		}
	}
	res, err := davClient.Do(req)
	if err != nil {
		return nil, errors.New("网盘连接失败，请检查网络后重试")
	}
	return res, nil
}

// 只对明确不存在的文件重新下载。权限、重定向和暂时的网络故障保留已下载状态。
func savedFileMissing(ctx context.Context, location, authorization string) bool {
	uri, err := url.Parse(location)
	if err != nil || uri.User != nil || uri.Host == "" || uri.Scheme != "http" && uri.Scheme != "https" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	u := uploader{uploadOptions: uploadOptions{Authorization: authorization}}
	response, err := u.send(ctx, http.MethodHead, remote{uri: location}, nil)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone
}

func (u *uploader) head(ctx context.Context, uri string) (remote, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	res, err := u.send(ctx, "HEAD", remote{uri: uri}, nil)
	if err != nil {
		return remote{}, err
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return remote{}, nil
	}
	if res.StatusCode/100 != 2 {
		return remote{}, fmt.Errorf("无法检查目标文件：HTTP %d", res.StatusCode)
	}
	return remote{uri, res.Header.Get("ETag"), res.Header.Get("Last-Modified")}, nil
}

// 仅在服务器读回内容与本地文件逐字节一致时，才恢复中断的提交。
func (u *uploader) verify(ctx context.Context, uri string) bool {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	res, err := u.send(ctx, "GET", remote{uri: uri}, nil)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength >= 0 && res.ContentLength != u.size {
		return false
	}
	f, err := u.root.Open(u.path)
	if err != nil {
		return false
	}
	defer f.Close()
	a, b := make([]byte, 65536), make([]byte, 65536)
	for left := u.size; left > 0; {
		n := min(left, int64(len(a)))
		if _, err := io.ReadFull(f, a[:n]); err != nil {
			return false
		}
		if _, err := io.ReadFull(res.Body, b[:n]); err != nil || !bytes.Equal(a[:n], b[:n]) {
			return false
		}
		left -= n
	}
	n, e := res.Body.Read(b[:1])
	return n == 0 && e == io.EOF
}

// 同一上传会话只探测一次待上传文件。探测失败时保留宿主的兼容路径。
func (u *uploader) higher(ctx context.Context, r remote, ext string) bool {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	res, err := u.send(ctx, "GET", r, nil)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength > maxAudio {
		return false
	}
	if tag := res.Header.Get("ETag"); r.tag != "" && tag != "" && tag != r.tag {
		return false
	}
	name := "quality-" + strconvTime() + "." + ext
	path := filepath.Join(u.task, name)
	f, err := u.root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false
	}
	defer u.root.Remove(path)
	n, err := io.Copy(f, io.LimitReader(res.Body, maxAudio+1))
	if f.Close() != nil || err != nil || n == 0 || n > maxAudio {
		return false
	}
	if u.incoming != nil {
		result, err := u.inspect(ctx, u.task, name)
		if ctx.Err() != nil {
			return false
		}
		if err == nil && result != nil && result.Quality != nil {
			return u.incoming.HigherThan(*result.Quality)
		}
	}
	u.mu.Lock()
	u.state.Probe = name
	u.mu.Unlock()
	defer func() { u.mu.Lock(); u.state.Probe = ""; u.mu.Unlock() }()
	select {
	case yes := <-u.answer:
		return yes
	case <-ctx.Done():
		return false
	}
}
func strconvTime() string { return fmt.Sprintf("%d", time.Now().UnixNano()) }
func (u *uploader) removeOld(ctx context.Context, old remote) bool {
	actual, err := u.head(ctx, old.uri)
	if err != nil || actual.uri == "" || old.tag == "" && old.date == "" || actual.tag != old.tag || actual.date != old.date {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	res, err := u.send(ctx, "DELETE", old, nil)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode/100 == 2 || res.StatusCode == 404
}

type meter struct {
	in   io.Reader
	u    *uploader
	sent chan struct{}
	n    int64
}

func (b *meter) Read(p []byte) (int, error) {
	n, err := b.in.Read(p)
	if n > 0 {
		b.n += int64(n)
		b.u.progress(b.n, &b.u.size, "")
		if b.n == b.u.size {
			close(b.sent)
		}
	}
	return n, err
}
func (u *uploader) put(ctx context.Context, r remote) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	file, err := u.root.Open(u.path)
	if err != nil {
		return errors.New("无法读取待上传音频")
	}
	sent := make(chan struct{})
	body := &meter{in: file, u: u, sent: sent}
	done := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		defer close(done)
		defer file.Close()
		res, err := u.send(ctx, "PUT", r, body)
		if err != nil {
			result <- err
			return
		}
		res.Body.Close()
		switch {
		case res.StatusCode == 423:
			result <- errors.New("服务器锁定了目标文件（HTTP 423），请等待服务器任务结束后重试")
		case res.StatusCode/100 != 2:
			result <- fmt.Errorf("上传失败：HTTP %d，已保存的文件不会被删除", res.StatusCode)
		default:
			result <- nil
		}
	}()
	var verifying chan struct{}
	defer func() {
		cancel()
		<-done
		if verifying != nil {
			<-verifying
		}
	}()
	var deadline <-chan time.Time
	var verified <-chan bool
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-result:
			if err == nil {
				return nil
			}
			if !strings.HasPrefix(err.Error(), "网盘连接失败") {
				return err
			}
			if sent != nil {
				select {
				case <-sent:
				default:
					return err
				}
			}
			u.message("核验远端文件")
			timeout, stop := context.WithTimeout(ctx, 90*time.Second)
			defer stop()
			for i := 0; i < 3; i++ {
				if i > 0 {
					select {
					case <-timeout.Done():
						return err
					case <-time.After(3 * time.Second):
					}
				}
				if u.verify(timeout, r.uri) {
					u.warn("上传响应中断，已核验远端文件完整")
					return nil
				}
			}
			return err
		case <-sent:
			sent = nil
			u.message("等待服务器保存")
			deadline = time.After(time.Duration(u.CommitMS) * time.Millisecond)
			ch := make(chan bool, 1)
			verified = ch
			verifying = make(chan struct{})
			go func() {
				defer close(verifying)
				for {
					select {
					case <-ctx.Done():
						return
					case <-time.After(time.Duration(u.ConfirmMS) * time.Millisecond):
					}
					u.message("核验服务器保存结果")
					if u.verify(ctx, r.uri) {
						ch <- true
						return
					}
					u.message("等待服务器保存")
				}
			}()
		case <-verified:
			u.warn("服务器响应较慢，已核验远端文件完整")
			return nil
		case <-deadline:
			u.mu.Lock()
			u.state.Expired = true
			u.mu.Unlock()
			return errors.New("等待服务器保存超时")
		}
	}
}
func (j *job) upload(ctx context.Context, base string, r command) error {
	opts := r.Upload
	parsed, err := url.Parse(r.URL)
	if err != nil || parsed.Host == "" || parsed.Scheme != "https" && parsed.Scheme != "http" || parsed.User != nil || opts == nil || opts.Name == "" || strings.ContainsAny(opts.Name, "/\\") || opts.CommitMS <= 0 || opts.ConfirmMS <= 0 {
		return errors.New("上传参数无效")
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return errors.New("无法打开下载暂存目录")
	}
	defer root.Close()
	path := filepath.Join(r.Task, opts.Name)
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 {
		return errors.New("无效的待上传音频")
	}
	u := uploader{job: j, uploadOptions: *opts, root: root, path: path, size: info.Size()}
	uri := parsed.JoinPath(url.PathEscape(opts.Name)).String()
	target, err := u.head(ctx, uri)
	if err != nil {
		return err
	}
	var old []remote
	switch {
	case target.uri != "" && opts.Recover:
		u.message("核验上次上传")
		if !u.verify(ctx, uri) {
			return errors.New("上次上传的文件未通过完整性核验，已保留远端文件，请检查网盘保存结果后重试")
		}
		u.warn("已核验上次上传的音频")
	default:
		if target.uri != "" {
			old = append(old, target)
		}
		ext := filepath.Ext(opts.Name)
		for _, suffix := range strings.Fields("mp3 flac m4a wav aac ogg opus ape aiff wma") {
			if strings.EqualFold(ext, "."+suffix) {
				continue
			}
			alt := parsed.JoinPath(url.PathEscape(strings.TrimSuffix(opts.Name, ext) + "." + suffix))
			item, err := u.head(ctx, alt.String())
			if err != nil {
				return err
			}
			if item.uri != "" {
				old = append(old, item)
			}
		}
		if len(old) > 0 && j.inspect != nil {
			if result, err := j.inspect(ctx, j.task, opts.Name); err == nil && result != nil {
				u.incoming = result.Quality
			}
		}
		for _, o := range old {
			path, _ := url.Parse(o.uri)
			if !u.higher(ctx, o, strings.TrimPrefix(filepath.Ext(path.Path), ".")) {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				u.warn("同名歌曲已存在，音质相同、更高或无法确认升级，已跳过上传")
				u.mu.Lock()
				u.state.Skipped = true
				u.state.Location = o.uri
				u.mu.Unlock()
				return nil
			}
		}
		target.uri = uri
		if err := u.put(ctx, target); err != nil {
			return err
		}
		if len(old) > 0 {
			u.warn("发现同名歌曲，新文件音质更高，已替换")
		}
		for _, o := range old {
			if o.uri != uri && !u.removeOld(ctx, o) {
				u.warn("高音质文件已保存，低音质旧文件未移除，请检查同名文件")
			}
		}
	}
	u.progress(u.size, &u.size, "")
	u.mu.Lock()
	u.state.Location = uri
	u.mu.Unlock()
	return nil
}
