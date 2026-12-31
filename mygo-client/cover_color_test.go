package main

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestCoverColorKeepsDominantHueReadable(t *testing.T) {
	pixels := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			pixels.SetNRGBA(x, y, color.NRGBA{R: 0xda, G: 0x48, B: 0x30, A: 0xff})
		}
	}
	tint := sampleCoverColor(pixels).tint
	if !tint.IsSet() || tint.R <= tint.G || tint.G <= tint.B || tint.B < 199 {
		t.Fatalf("封面强调色不符合预期：%v", tint)
	}
}

func TestCoverPixelAlpha(t *testing.T) {
	bounds := image.Rect(10, 20, 11, 21)
	for _, img := range []draw.Image{image.NewRGBA(bounds), image.NewNRGBA(bounds)} {
		for _, alpha := range []uint8{0, 24, 128, 255} {
			img.Set(10, 20, color.NRGBA{R: 240, G: 86, B: 3, A: alpha})
			want := color.NRGBAModel.Convert(img.At(10, 20)).(color.NRGBA)
			if got := coverPixel(img, 10, 20); got != want {
				t.Fatalf("透明度 %d 的像素发生变化，得到 %v，预期 %v", alpha, got, want)
			}
		}
	}
}

func TestCoverColorFallsBackOnTransparentOrInvalidImage(t *testing.T) {
	transparent := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	if sampleCoverColor(transparent) != (coverPalette{}) {
		t.Fatal("透明封面产生了强调色")
	}
	if bitmap, pixels := decodePlaybackCover(t.Context(), []byte("无效封面")); bitmap != nil || pixels != nil {
		t.Fatal("无效封面不应提供取色和背景像素")
	}
}

func TestCoverPaletteKeepsColorsInTheirRegions(t *testing.T) {
	pixels := image.NewNRGBA(image.Rect(10, 20, 14, 24))
	for y := 20; y < 24; y++ {
		for x := 10; x < 14; x++ {
			pixel := color.NRGBA{B: 240, A: 255}
			if x < 12 {
				pixel = color.NRGBA{R: 220, A: 255}
			}
			pixels.SetNRGBA(x, y, pixel)
		}
	}
	lights := sampleCoverColor(pixels).lights
	if lights[0].R != 220 || lights[2].R != 220 || lights[1].B != 240 || lights[3].B != 240 {
		t.Fatalf("背景颜色应保留封面的分区：%+v", lights)
	}
}
