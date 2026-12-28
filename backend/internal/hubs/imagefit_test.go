package hubs

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
)

func solid(w, h int, c color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, nil)
	return b.Bytes()
}

func TestCoverFit_CropsAWidePictureToThePosterShapeAndLeavesAPosterAlone(t *testing.T) {
	out, ok := coverFit(solid(320, 180, color.RGBA{200, 30, 30, 255}), 120, 180)
	if !ok {
		t.Fatal("a 16:9 picture is cropped")
	}
	got, _, err := image.Decode(bytes.NewReader(out))
	if err != nil || got.Bounds().Dx() != 120 || got.Bounds().Dy() != 180 {
		t.Fatalf("size %v: %v", got.Bounds(), err)
	}
	if r, _, _, _ := got.At(60, 90).RGBA(); r>>8 < 150 {
		t.Errorf("the colour survives: %d", r>>8)
	}
	if _, ok := coverFit(solid(240, 360, color.White), 240, 360); ok {
		t.Error("a poster is left alone")
	}
	if _, ok := coverFit(solid(250, 360, color.White), 240, 360); ok {
		t.Error("near a poster's shape counts as one")
	}
	if _, ok := coverFit([]byte("not a picture"), 240, 360); ok {
		t.Error("garbage is left alone")
	}
	if _, ok := coverFit(solid(100, 300, color.White), 240, 360); !ok {
		t.Error("a tall picture is cropped too")
	}
}

type detailLookup struct{}

func (detailLookup) Find(context.Context, string, string, int) ([]boxmatch.Candidate, error) {
	return nil, nil
}
func (detailLookup) Detail(_ context.Context, kind, title string, _ int) (string, float64) {
	if title == "Quittenkuchen" {
		return "A film text", 7.4
	}
	return "", 0
}

func TestBoxTitleDetails_TMDBTextAndRatingFillTheRecordingsPage(t *testing.T) {
	h := &LibraryHub{BoxLookup: detailLookup{}}
	var d tvDetail
	h.tvBoxDetails(context.Background(), &d, index.Row{Title: "Quittenkuchen", Kind: "film"})
	if d.D != "A film text" || d.R != 7.4 {
		t.Fatalf("detail: %+v", d)
	}
	var none tvDetail
	h.tvBoxDetails(context.Background(), &none, index.Row{Title: "Unknown", Kind: "film"})
	if none.D != "" || none.R != 0 {
		t.Fatalf("nothing found: %+v", none)
	}
	(&LibraryHub{}).tvBoxDetails(context.Background(), &none, index.Row{Title: "X"}) // no lookup set up: nothing, no panic
}
