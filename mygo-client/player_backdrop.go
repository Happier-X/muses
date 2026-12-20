package main

import (
	"bytes"
	"image"
	stddraw "image/draw"
	_ "image/jpeg"
	_ "image/png"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"
)

// playerBackdrop 复刻原版播放页背景：封面铺满、缩放 1.08、模糊后以 0.75 透明度压在深色底上。
func playerBackdrop(cover func() *ui.Bitmap) {
	view := ui.Current()
	layer := ui.Box().Style(
		s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill),
		s.Background(s.Hex("#05070d")), s.Overflow(s.Clip),
	)
	layer.Children(func() {
		ui.Dynamic(func() {
			bitmap := cover()
			if bitmap == nil {
				ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill)).
					Draw(func(p *ui.Painter, bounds ui.Rect) {
						if bounds.Empty() {
							return
						}
						p.FillGradient(bounds, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
							{At: 0, Color: s.Hex("#1a1e2e")},
							{At: .55, Color: s.Hex("#0d0f1a")},
							{At: 1, Color: s.Hex("#05070d")},
						}}, 0)
					})
				return
			}
			ui.Image(bitmap).Fit(ui.Cover).Style(
				s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill),
				s.Scale(1.08), s.Opacity(.75),
			)
			ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill)).
				Draw(func(p *ui.Painter, bounds ui.Rect) {
					if bounds.Empty() {
						return
					}
					p.FillGradient(bounds, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
						{At: 0, Color: s.RGBA(0, 0, 0, .165)},
						{At: .55, Color: s.RGBA(5, 7, 13, .4125)},
						{At: 1, Color: s.RGBA(5, 7, 13, .69)},
					}}, 0)
					if view.Preferences().HighContrast {
						return
					}
					p.FillRadialGradient(bounds, ui.RadialGradient{
						Center: ui.Point{X: .5, Y: .28}, Radius: max(bounds.W, bounds.H) * .84,
						Stops: []ui.GradientStop{{At: 0, Color: s.RGBA(255, 255, 255, .0525)}, {At: 1, Color: s.Transparent}},
					}, 0)
				})
		})
	})
}

// blurCover 先用约 160 像素做三次盒式模糊，再放大铺满，得到原版 28dp 的柔和背景。
func blurCover(data []byte) *ui.Bitmap {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	bounds := src.Bounds()
	if bounds.Empty() {
		return nil
	}
	side := max(bounds.Dx(), bounds.Dy())
	w, h := max(1, bounds.Dx()*160/side), max(1, bounds.Dy()*160/side)
	small := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(small, small.Bounds(), src, bounds, stddraw.Over, nil)
	blurRGBA(small, 4, 3)
	return ui.NewBitmap(small)
}

func blurRGBA(img *image.RGBA, radius, passes int) {
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	if width < 2 || height < 2 || radius <= 0 {
		return
	}
	row := make([]byte, width*4)
	column := make([]byte, height*4)
	for range passes {
		for y := range height {
			start := y * img.Stride
			blurLine(row, img.Pix[start:start+width*4], width, radius)
			copy(img.Pix[start:start+width*4], row)
		}
		for x := range width {
			for y := range height {
				copy(column[y*4:y*4+4], img.Pix[y*img.Stride+x*4:y*img.Stride+x*4+4])
			}
			blurLine(column, column, height, radius)
			for y := range height {
				copy(img.Pix[y*img.Stride+x*4:y*img.Stride+x*4+4], column[y*4:y*4+4])
			}
		}
	}
}

func blurLine(dst, src []byte, n, radius int) {
	if n <= 0 {
		return
	}
	radius = min(radius, n)
	var sum [4]int
	count := 0
	for i := 0; i <= radius && i < n; i++ {
		for k := range 4 {
			sum[k] += int(src[i*4+k])
		}
		count++
	}
	for i := range n {
		for k := range 4 {
			dst[i*4+k] = byte(sum[k] / count)
		}
		if add := i + radius + 1; add < n {
			for k := range 4 {
				sum[k] += int(src[add*4+k])
			}
			count++
		}
		if drop := i - radius; drop >= 0 {
			for k := range 4 {
				sum[k] -= int(src[drop*4+k])
			}
			count--
		}
	}
}
