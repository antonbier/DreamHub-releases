package hubs

import "image/color"

func colorRGBA(v [4]float64) color.RGBA {
	c := func(f float64) uint8 {
		if f < 0 {
			return 0
		}
		if f > 255 {
			return 255
		}
		return uint8(f + 0.5)
	}
	return color.RGBA{c(v[0]), c(v[1]), c(v[2]), c(v[3])}
}
