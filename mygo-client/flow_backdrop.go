package main

import (
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
)

type flowCover struct {
	width, height int
	pixels        []uint32
}

func flowClampInt(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func flowClampByte(value float64) uint32 {
	if value < 0 {
		return 0
	}
	if value > 255 {
		return 255
	}
	return uint32(math.Round(value))
}

func flowSmooth(value float64) float64 {
	return value * value * (3 - 2*value)
}

func flowMix(first, second, fraction float64) float64 {
	return first + (second-first)*fraction
}

func flowPack(alpha, red, green, blue uint32) uint32 {
	return (alpha&255)<<24 | (red&255)<<16 | (green&255)<<8 | blue&255
}

func preprocessFlowCover(src image.Image) *flowCover {
	bounds := src.Bounds()
	if bounds.Empty() {
		return nil
	}
	srcWidth, srcHeight := bounds.Dx(), bounds.Dy()
	shortSide := min(srcWidth, srcHeight)
	scale := 96.0 / float64(shortSide)
	width := flowClampInt(int(math.Round(float64(srcWidth)*scale)), 1, 256)
	height := flowClampInt(int(math.Round(float64(srcHeight)*scale)), 1, 256)
	pixels := make([]uint32, width*height)
	for y := range height {
		sy := flowClampInt(int(float64(y)/scale), 0, srcHeight-1)
		for x := range width {
			sx := flowClampInt(int(float64(x)/scale), 0, srcWidth-1)
			pixel := coverPixel(src, bounds.Min.X+sx, bounds.Min.Y+sy)
			red, green, blue := float64(pixel.R), float64(pixel.G), float64(pixel.B)
			gray := red*.3 + green*.59 + blue*.11
			pixels[y*width+x] = flowPack(
				uint32(pixel.A),
				flowClampByte(gray*-.2+red*1.2),
				flowClampByte(gray*-.2+green*1.2),
				flowClampByte(gray*-.2+blue*1.2),
			)
		}
	}
	tmp := make([]uint32, len(pixels))
	for range 3 {
		flowBoxBlur(pixels, tmp, width, height, 2)
	}
	return &flowCover{width: width, height: height, pixels: pixels}
}

const flowMaxRadius = 12

// 窗口最多 25 个像素，通道和最多 6375。倒数向上取整后的误差小于
// 6375/2²⁰，低于相邻余数对应的 1/25，右移取整与整数除法完全一致。
func flowChannelAverage(radius int) func(int) uint32 {
	const shift = 20
	window := radius*2 + 1
	reciprocal := uint32(((1 << shift) + window - 1) / window)
	return func(sum int) uint32 { return uint32(sum) * reciprocal >> shift }
}

// 横向结果全部写入临时区后，纵向结果可直接写回原像素。
func flowBoxBlur(src, tmp []uint32, width, height, radius int) {
	if width <= 1 || height <= 1 || len(src) < width*height {
		return
	}
	avg := flowChannelAverage(radius)
	for y := range height {
		var alpha, red, green, blue int
		for k := -radius; k <= radius; k++ {
			value := src[y*width+flowClampInt(k, 0, width-1)]
			alpha += int(value >> 24 & 255)
			red += int(value >> 16 & 255)
			green += int(value >> 8 & 255)
			blue += int(value & 255)
		}
		for x := range width {
			tmp[y*width+x] = flowPack(avg(alpha), avg(red), avg(green), avg(blue))
			sub := src[y*width+flowClampInt(x-radius, 0, width-1)]
			add := src[y*width+flowClampInt(x+radius+1, 0, width-1)]
			alpha += int(add>>24&255) - int(sub>>24&255)
			red += int(add>>16&255) - int(sub>>16&255)
			green += int(add>>8&255) - int(sub>>8&255)
			blue += int(add&255) - int(sub&255)
		}
	}
	for x := range width {
		var alpha, red, green, blue int
		for k := -radius; k <= radius; k++ {
			value := tmp[flowClampInt(k, 0, height-1)*width+x]
			alpha += int(value >> 24 & 255)
			red += int(value >> 16 & 255)
			green += int(value >> 8 & 255)
			blue += int(value & 255)
		}
		for y := range height {
			src[y*width+x] = flowPack(avg(alpha), avg(red), avg(green), avg(blue))
			sub := tmp[flowClampInt(y-radius, 0, height-1)*width+x]
			add := tmp[flowClampInt(y+radius+1, 0, height-1)*width+x]
			alpha += int(add>>24&255) - int(sub>>24&255)
			red += int(add>>16&255) - int(sub>>16&255)
			green += int(add>>8&255) - int(sub>>8&255)
			blue += int(add&255) - int(sub&255)
		}
	}
}

func sampleFlowRegion(cover *flowCover, horizontal, vertical float64) uint32 {
	centerX := int(horizontal * float64(cover.width))
	centerY := int(vertical * float64(cover.height))
	stepX := max(1, cover.width/30)
	stepY := max(1, cover.height/30)
	var red, green, blue uint32
	for row := -2; row <= 2; row++ {
		for column := -2; column <= 2; column++ {
			x := flowClampInt(centerX+column*stepX, 0, cover.width-1)
			y := flowClampInt(centerY+row*stepY, 0, cover.height-1)
			pixel := cover.pixels[y*cover.width+x]
			red += pixel >> 16 & 255
			green += pixel >> 8 & 255
			blue += pixel & 255
		}
	}
	return flowPack(255, red/25, green/25, blue/25)
}

type flowRGB struct{ red, green, blue float64 }

// 每个播放页串行渲染，复用计算区。
type flowRenderer struct {
	work []uint32
	rows [4][160]flowRGB
}

// 同一列的横向插值只依赖四行采样点。保留浮点精度，纵向混合后再取整。
func (r *flowRenderer) interpolateRows(grid [16]uint32, width int) {
	for x := range width {
		pos := (float64(x) + .5) / float64(width) * 3
		left := flowClampInt(int(pos), 0, 2)
		blend := flowSmooth(pos - float64(left))
		for y := range r.rows {
			a, b := grid[y*4+left], grid[y*4+left+1]
			r.rows[y][x] = flowRGB{
				flowMix(float64(a>>16&255), float64(b>>16&255), blend),
				flowMix(float64(a>>8&255), float64(b>>8&255), blend),
				flowMix(float64(a&255), float64(b&255), blend),
			}
		}
	}
}

func (r *flowRenderer) render(cover *flowCover, viewportWidth, viewportHeight int, timeSeconds float64, result *image.RGBA) *image.RGBA {
	if cover == nil || cover.width <= 0 || cover.height <= 0 {
		return nil
	}
	width := flowClampInt(viewportWidth/16, 1, len(r.rows[0]))
	height := flowClampInt(viewportHeight/16, 1, 240)
	var grid [16]uint32
	for row := range 4 {
		for column := range 4 {
			phase := float64(row)*1.7 + float64(column)*2.3
			positionX := (float64(column)+.5)/4 + math.Sin(timeSeconds*2*math.Pi/13+phase)*.12
			positionY := (float64(row)+.5)/4 + math.Cos(timeSeconds*2*math.Pi/17+phase)*.12
			grid[row*4+column] = sampleFlowRegion(cover, positionX, positionY)
		}
	}
	r.interpolateRows(grid, width)
	n := width * height
	if cap(r.work) < 2*n {
		r.work = make([]uint32, 2*n)
	}
	pixels := r.work[:n]
	for row := range height {
		vertical := (float64(row) + .5) / float64(height) * 3
		top := flowClampInt(int(vertical), 0, 2)
		verticalBlend := flowSmooth(min(1, max(0, vertical-float64(top))))
		for column := range width {
			upper, lower := r.rows[top][column], r.rows[top+1][column]
			red := flowMix(upper.red, lower.red, verticalBlend)
			green := flowMix(upper.green, lower.green, verticalBlend)
			blue := flowMix(upper.blue, lower.blue, verticalBlend)
			peak := max(red, green, blue)
			brightness := 1.0
			if peak > 158 {
				brightness = 158 / peak
			}
			pixels[row*width+column] = flowPack(255,
				flowClampByte(red*brightness), flowClampByte(green*brightness), flowClampByte(blue*brightness))
		}
	}
	radius := flowClampInt(max(width, height)/18, 1, flowMaxRadius)
	flowBoxBlur(pixels, r.work[n:2*n], width, height, radius)
	// 色场始终不透明，可直接输出 MyGo 能接管的预乘 RGBA。
	if result == nil || result.Rect.Dx() != width || result.Rect.Dy() != height {
		result = image.NewRGBA(image.Rect(0, 0, width, height))
	}
	for index, pixel := range pixels {
		result.Pix[index*4] = byte(pixel >> 16)
		result.Pix[index*4+1] = byte(pixel >> 8)
		result.Pix[index*4+2] = byte(pixel)
		result.Pix[index*4+3] = byte(pixel >> 24)
	}
	return result
}
