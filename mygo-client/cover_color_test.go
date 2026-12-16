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
	tint := sampleCoverColor(pixels)
	if !tint.IsSet() || tint.R <= tint.G || tint.G <= tint.B || tint.B < 199 {
		t.Fatalf("封面强调色不符合预期：%v", tint)
	}
}

func TestCoverColorFallsBackOnTransparentOrInvalidImage(t *testing.T) {
	transparent := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	if sampleCoverColor(transparent).IsSet() {
		t.Fatal("透明封面产生了强调色")
	}
	if coverColor([]byte("无效封面")).IsSet() {
		t.Fatal("无效封面产生了强调色")
	}
}
