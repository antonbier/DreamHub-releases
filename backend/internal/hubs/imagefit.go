package hubs

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png" // a PNG is read too
)

// coverFit crops a picture to the shape w:h from its middle and scales it to exactly w x h: a landscape
// "poster" (an episode still, a banner) fills a poster's place on the TV instead of lying small in it. A
// picture that is already near that shape is left alone (ok false). The TV's screens show a picture at its
// own size and cannot crop it themselves.
func coverFit(b []byte, w, h int) ([]byte, bool) {
	if w <= 0 || h <= 0 {
		return nil, false
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, false
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if sw <= 0 || sh <= 0 {
		return nil, false
	}
	// a poster is 2:3; within 6 percent of it counts as one
	want := float64(w) / float64(h)
	have := float64(sw) / float64(sh)
	if have > want*0.94 && have < want*1.06 {
		return nil, false
	}
	return cropScale(src, w, h)
}

// squareFit crops a picture to the shape w:h from its middle and scales it to exactly w x h, whatever its shape
// (a cover for a corner of the screen: small, a few ten kilobytes).
func squareFit(b []byte, w, h int) ([]byte, bool) {
	if w <= 0 || h <= 0 {
		return nil, false
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil || src.Bounds().Dx() <= 0 || src.Bounds().Dy() <= 0 {
		return nil, false
	}
	return cropScale(src, w, h)
}

// cropScale takes the middle of src in the shape w:h (a poster shape keeps the top: faces and titles sit there)
// and scales it to w x h as a JPEG.
func cropScale(src image.Image, w, h int) ([]byte, bool) {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	want := float64(w) / float64(h)
	have := float64(sw) / float64(sh)
	cw, ch := sw, sh
	if have > want { // too wide: take the middle
		cw = int(float64(sh) * want)
	} else { // too tall: take the top (faces and titles sit there)
		ch = int(float64(sw) / want)
	}
	x0 := src.Bounds().Min.X + (sw-cw)/2
	y0 := src.Bounds().Min.Y
	if have > want {
		y0 = src.Bounds().Min.Y + (sh-ch)/2
	}
	crop := image.Rect(x0, y0, x0+cw, y0+ch)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	scaleBilinear(dst, src, crop)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, false
	}
	return out.Bytes(), true
}

// scaleBilinear fills dst with the part crop of src, scaled to dst's size.
func scaleBilinear(dst draw.Image, src image.Image, crop image.Rectangle) {
	dw, dh := dst.Bounds().Dx(), dst.Bounds().Dy()
	for y := 0; y < dh; y++ {
		fy := (float64(y)+0.5)*float64(crop.Dy())/float64(dh) - 0.5
		y0 := int(fy)
		if fy < 0 {
			y0, fy = 0, 0
		}
		ty := fy - float64(y0)
		y1 := min(y0+1, crop.Dy()-1)
		for x := 0; x < dw; x++ {
			fx := (float64(x)+0.5)*float64(crop.Dx())/float64(dw) - 0.5
			x0 := int(fx)
			if fx < 0 {
				x0, fx = 0, 0
			}
			tx := fx - float64(x0)
			x1 := min(x0+1, crop.Dx()-1)
			var rgba [4]float64
			for i, p := range [4]struct {
				x, y int
				w    float64
			}{{x0, y0, (1 - tx) * (1 - ty)}, {x1, y0, tx * (1 - ty)}, {x0, y1, (1 - tx) * ty}, {x1, y1, tx * ty}} {
				_ = i
				r, g, b, a := src.At(crop.Min.X+p.x, crop.Min.Y+p.y).RGBA()
				rgba[0] += float64(r>>8) * p.w
				rgba[1] += float64(g>>8) * p.w
				rgba[2] += float64(b>>8) * p.w
				rgba[3] += float64(a>>8) * p.w
			}
			dst.Set(x, y, colorRGBA(rgba))
		}
	}
}
