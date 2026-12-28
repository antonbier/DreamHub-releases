package tmdb_test

import (
	"context"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/tmdb"
	"github.com/antonbier/DreamHub/backend/internal/tmdb/mock"
)

func TestCountingCountsWhatGoesOut(t *testing.T) {
	c := tmdb.NewCounting(mock.New())
	ctx := context.Background()
	c.Search(ctx, "k", "Tatort", "de")
	c.Search(ctx, "k", "Bones", "de")
	c.Details(ctx, "k", "tv", 1002, "de")
	c.Image(ctx, "w185", "/mock-tatort.png")
	c.Image(ctx, "original", "/x.jpg") // refused by the client: counted as an error too
	c.Genres(ctx, "k", "de")
	got := c.Counts()
	if got.Search != 2 || got.Details != 1 || got.Images != 2 || got.Other != 1 || got.Errors != 1 {
		t.Errorf("%+v", got)
	}
}
