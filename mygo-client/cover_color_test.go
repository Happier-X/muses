package main

import (
	"image"
	"image/color"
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

func TestCoverColorFallsBackOnTransparentOrInvalidImage(t *testing.T) {
	transparent := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	if sampleCoverColor(transparent) != (coverPalette{}) {
		t.Fatal("透明封面产生了强调色")
	}
	if coverColor([]byte("无效封面")) != (coverPalette{}) {
		t.Fatal("无效封面产生了强调色")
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
