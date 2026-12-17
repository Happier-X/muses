package main

import "testing"

func TestMiniPlayerSwipeDirection(t *testing.T) {
	cases := []struct {
		offset, velocity float32
		want             string
	}{
		{-48, 0, "next"},
		{48, 0, "previous"},
		{-47, 0, ""},
		{47, 0, ""},
		{-16, -801, "next"},
		{16, 801, "previous"},
		{-15, -1200, ""},
		{15, 1200, ""},
		{-16, 1200, ""},
	}
	for _, sample := range cases {
		if got := miniPlayerSwipeDirection(sample.offset, sample.velocity); got != sample.want {
			t.Errorf("位移 %g、速度 %g 时得到 %q，预期 %q", sample.offset, sample.velocity, got, sample.want)
		}
	}
}
