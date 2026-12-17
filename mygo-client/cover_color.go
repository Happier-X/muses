package main

import (
	"bytes"
	"image"
	"image/color"
	"math"

	s "github.com/egoist/mygo/style"
)

type coverColorSample struct {
	count, red, green, blue int
}

func (sample *coverColorSample) add(pixel color.NRGBA) {
	sample.count++
	sample.red += int(pixel.R)
	sample.green += int(pixel.G)
	sample.blue += int(pixel.B)
}

func (sample coverColorSample) rgb() (float64, float64, float64) {
	divisor := float64(sample.count) * 255
	return float64(sample.red) / divisor, float64(sample.green) / divisor, float64(sample.blue) / divisor
}

type coverPalette struct {
	tint   s.Color
	lights [4]s.Color
}

func coverColor(data []byte) coverPalette {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > (16_000_000/config.Height) {
		return coverPalette{}
	}
	pixels, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return coverPalette{}
	}
	return sampleCoverColor(pixels)
}

// 按旧版 KMP 的封面算法分桶，再把主色提亮到适合深色播放页的范围。
func sampleCoverColor(pixels image.Image) coverPalette {
	var buckets [4096]coverColorSample
	var fallback coverColorSample
	var regions [4]coverColorSample
	brightNeutral, eligible := 0, 0
	bounds := pixels.Bounds()
	stepX, stepY := max(1, bounds.Dx()/36), max(1, bounds.Dy()/36)
	for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
		for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
			pixel := color.NRGBAModel.Convert(pixels.At(x, y)).(color.NRGBA)
			if pixel.A <= 24 {
				continue
			}
			fallback.add(pixel)
			column := min(1, 2*(x-bounds.Min.X)/bounds.Dx())
			row := min(1, 2*(y-bounds.Min.Y)/bounds.Dy())
			regions[2*row+column].add(pixel)
			peak := float64(max(pixel.R, pixel.G, pixel.B))
			if peak == 0 {
				continue
			}
			value := peak / 255
			saturation := (peak - float64(min(pixel.R, pixel.G, pixel.B))) / peak
			if value > .78 && saturation < .18 {
				brightNeutral++
			}
			if value <= .08 || (value > .94 && saturation < .20) {
				continue
			}
			eligible++
			key := int(pixel.R>>4)<<8 | int(pixel.G>>4)<<4 | int(pixel.B>>4)
			buckets[key].add(pixel)
		}
	}
	if fallback.count == 0 {
		return coverPalette{}
	}
	best := fallback
	if float64(brightNeutral)/float64(fallback.count) <= .56 || float64(eligible)/float64(fallback.count) >= .24 {
		var bestScore float64
		for _, bucket := range &buckets {
			if bucket.count == 0 {
				continue
			}
			r, g, b := bucket.rgb()
			peak := max(r, g, b)
			saturation := (peak - min(r, g, b)) / peak
			luminance := .2126*r + .7152*g + .0722*b
			balance := 1 - min(.50, math.Abs(luminance-.50))*1.25
			score := float64(bucket.count) * (.55 + saturation*1.65) * (.75 + balance*.55)
			if score > bestScore {
				best, bestScore = bucket, score
			}
		}
	}
	r, g, b := best.rgb()
	boost := min(2.4, max(1, .86/max(r, g, b, .01)))
	pastel := func(channel float64) uint8 {
		return uint8(math.Round(255 * (.78 + .22*min(channel*boost, 1))))
	}
	palette := coverPalette{tint: s.RGB(pastel(r), pastel(g), pastel(b))}
	for i, region := range regions {
		if region.count == 0 {
			region = best
		}
		r, g, b := region.rgb()
		palette.lights[i] = s.RGB(uint8(math.Round(r*255)), uint8(math.Round(g*255)), uint8(math.Round(b*255)))
	}
	return palette
}
