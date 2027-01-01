package main

import (
	"bytes"
	"context"
	"image"
	_ "image/gif"
	"image/png"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"muses/mygo-client/internal/transfer"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	coverInputLimit   = transfer.CoverLimit
	previewCacheLimit = 2 << 20
)

// 原图不驻留内存。列表和歌词共用缩略图及取色结果，失败不缓存。
type coverPreview struct {
	png    []byte
	accent uint32
}

type previewLoad struct {
	done     chan struct{}
	preview  coverPreview
	canceled bool
}

type previewCache struct {
	mu      sync.Mutex
	entries map[string]coverPreview
	loading map[string]*previewLoad
	recent  []string
	bytes   int
}

var mobilePreviews previewCache

func (c *previewCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries, c.recent, c.bytes, c.loading = nil, nil, 0, nil
}

func (c *previewCache) touch(key string) {
	for i, k := range c.recent {
		if k == key {
			c.recent = append(c.recent[:i], c.recent[i+1:]...)
			break
		}
	}
	c.recent = append(c.recent, key)
}
func (c *previewCache) rememberLocked(key string, v coverPreview) {
	if len(v.png) == 0 || cap(v.png) > previewCacheLimit {
		return
	}
	if c.entries == nil {
		c.entries = map[string]coverPreview{}
	}
	c.touch(key)
	// 按底层缓冲区容量计费，同一封面并发加载时只计最后一份。
	c.bytes += cap(v.png) - cap(c.entries[key].png)
	c.entries[key] = v
	for len(c.recent) > 20 || c.bytes > previewCacheLimit {
		c.bytes -= cap(c.entries[c.recent[0]].png)
		delete(c.entries, c.recent[0])
		c.recent = c.recent[1:]
	}
}

func readCoverInput(ctx context.Context, uri string) []byte {
	if strings.HasPrefix(uri, "https://") || strings.HasPrefix(uri, "http://") {
		var data []byte
		transfer.ReadRemoteCover(ctx, uri, func(reader io.Reader, size int64) bool {
			data = readCoverData(reader, size)
			return len(data) > 0
		})
		return data
	}
	f, err := os.Open(uri)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	return readCoverData(f, info.Size())
}

func readCoverData(reader io.Reader, size int64) []byte {
	if size > coverInputLimit || size == 0 {
		return nil
	}
	if size > 0 {
		// 已知长度时一次分配，多读一个字节以拒绝读取期间发生的长度变化。
		data := make([]byte, size+1)
		n, err := io.ReadFull(reader, data)
		if int64(n) != size || err != io.ErrUnexpectedEOF {
			return nil
		}
		return data[:n]
	}
	data, err := io.ReadAll(io.LimitReader(reader, coverInputLimit+1))
	if err != nil || len(data) > coverInputLimit {
		return nil
	}
	return data
}

// 超大原图交给系统降采样，避免在 Go 堆中展开整张相片。
func decodePreview(data []byte, systemThumbnail bool) coverPreview {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Height <= 0 || cfg.Width <= 0 || cfg.Width > 4_000_000/cfg.Height {
		return coverPreview{}
	}
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return coverPreview{}
	}
	sample := 1
	for max(cfg.Width, cfg.Height)/(2*sample) >= 160 {
		sample *= 2
	}
	if sample > 1 {
		bounds := image.Rect(0, 0, max(1, cfg.Width/sample), max(1, cfg.Height/sample))
		var small draw.Image
		// 不透明封面可直接走缩放器的 RGBA 快速路径，透明图保留非预乘精度。
		if src, ok := img.(interface{ Opaque() bool }); ok && src.Opaque() {
			small = image.NewRGBA(bounds)
		} else {
			small = image.NewNRGBA(bounds)
		}
		draw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = small
	}
	// 安卓系统已降采样并编码过的 PNG 可以直接复用，原图仍需重新编码。
	if !systemThumbnail || format != "png" || sample > 1 || cap(data) > 512<<10 {
		var out bytes.Buffer
		if png.Encode(&out, img) != nil {
			return coverPreview{}
		}
		data = out.Bytes()
	}
	color := sampleCoverColor(img).tint
	accent := uint32(0xffffffff)
	if color.IsSet() {
		accent = 0xff000000 | uint32(color.R)<<16 | uint32(color.G)<<8 | uint32(color.B)
	}
	return coverPreview{data, accent}
}

func (c *previewCache) load(ctx context.Context, uri string, systemDecode func([]byte) []byte) coverPreview {
	if uri == "" || ctx.Err() != nil {
		return coverPreview{}
	}
	key := uri
	if strings.HasPrefix(uri, "file://") {
		u, err := url.Parse(uri)
		if err != nil {
			return coverPreview{}
		}
		uri = u.Path
	}
	if strings.HasPrefix(uri, "content://") || strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://") {
		key += "\x00" + strconv.FormatInt(time.Now().Unix()/300, 10)
	} else {
		info, err := os.Stat(uri)
		if err != nil || !info.Mode().IsRegular() || info.Size() > coverInputLimit {
			return coverPreview{}
		}
		key += "\x00" + strconv.FormatInt(info.ModTime().UnixNano(), 10) + ":" + strconv.FormatInt(info.Size(), 10)
	}
	// 列表、播放页和悬浮歌词请求同一封面时，只让一个调用者解码。
	// 系统解码可能依赖当前 JNI 线程，不能移到新协程。
	for ctx.Err() == nil {
		c.mu.Lock()
		if v, ok := c.entries[key]; ok {
			c.touch(key)
			c.mu.Unlock()
			return v
		}
		if wait := c.loading[key]; wait != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return coverPreview{}
			case <-wait.done:
				// 首个调用者取消时，仍然可见的页面可以自行重试。
				if wait.canceled {
					continue
				}
				return wait.preview
			}
		}
		if c.loading == nil {
			c.loading = make(map[string]*previewLoad)
		}
		job := &previewLoad{done: make(chan struct{})}
		c.loading[key] = job
		c.mu.Unlock()
		defer func() {
			c.mu.Lock()
			if c.loading[key] == job {
				delete(c.loading, key)
				c.rememberLocked(key, job.preview)
			}
			job.canceled = len(job.preview.png) == 0 && ctx.Err() != nil
			close(job.done)
			c.mu.Unlock()
		}()
		job.preview = loadPreview(ctx, uri, systemDecode)
		return job.preview
	}
	return coverPreview{}
}

func loadPreview(ctx context.Context, uri string, systemDecode func([]byte) []byte) coverPreview {
	var raw []byte
	var v coverPreview
	if !strings.HasPrefix(uri, "content://") {
		request, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		raw = readCoverInput(request, uri)
		if len(raw) == 0 {
			return v
		}
		v = decodePreview(raw, false)
	}
	if len(v.png) == 0 && systemDecode != nil && ctx.Err() == nil {
		v = decodePreview(systemDecode(raw), true)
	}
	return v
}
