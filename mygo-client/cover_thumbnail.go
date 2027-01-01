package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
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

// 透明缩略图按像素中心做双线性降采样。直接写入预乘的 16 位颜色，
// 由 SetRGBA64 一次转为非预乘像素，避免通用 Set 对每个颜色做接口分配。
func downsampleTransparent(src *image.NRGBA, bounds image.Rectangle) *image.NRGBA {
	dst := image.NewNRGBA(bounds)
	r := src.Bounds()
	sx, sy := float64(r.Dx())/float64(bounds.Dx()), float64(r.Dy())/float64(bounds.Dy())
	for y := range bounds.Dy() {
		v := (float64(y)+0.5)*sy - 0.5
		y0 := r.Min.Y + int(v)
		y1 := min(y0+1, r.Max.Y-1)
		fy := v - float64(int(v))
		for x := range bounds.Dx() {
			u := (float64(x)+0.5)*sx - 0.5
			x0 := r.Min.X + int(u)
			x1 := min(x0+1, r.Max.X-1)
			fx := u - float64(int(u))
			a, b := src.RGBA64At(x0, y0), src.RGBA64At(x1, y0)
			c, d := src.RGBA64At(x0, y1), src.RGBA64At(x1, y1)
			blend := func(a, b, c, d uint16) uint16 {
				top := float64(a)*(1-fx) + float64(b)*fx
				bottom := float64(c)*(1-fx) + float64(d)*fx
				return uint16(top*(1-fy) + bottom*fy)
			}
			dst.SetRGBA64(bounds.Min.X+x, bounds.Min.Y+y, color.RGBA64{
				R: blend(a.R, b.R, c.R, d.R), G: blend(a.G, b.G, c.G, d.G),
				B: blend(a.B, b.B, c.B, d.B), A: blend(a.A, b.A, c.A, d.A),
			})
		}
	}
	return dst
}

func scalePreview(img image.Image, bounds image.Rectangle) image.Image {
	var small draw.Image
	if src, ok := img.(interface{ Opaque() bool }); ok && src.Opaque() {
		small = image.NewRGBA(bounds)
	} else if src, ok := img.(*image.NRGBA); ok {
		return downsampleTransparent(src, bounds)
	} else {
		small = image.NewNRGBA(bounds)
	}
	draw.ApproxBiLinear.Scale(small, bounds, img, img.Bounds(), draw.Src, nil)
	return small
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
		img = scalePreview(img, bounds)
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
