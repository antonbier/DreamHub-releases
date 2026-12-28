package index

import "context"

// fillPosters gives the box entries without a stored picture the one the plugin source names.
func (x *Index) fillPosters(ctx context.Context, rows []Row) {
	if x.PosterFill == nil && x.ServerPosterFill == nil {
		return
	}
	for i := range rows {
		r := &rows[i]
		if r.Poster != "" || (r.Kind != "film" && r.Kind != "series" && r.Kind != "movie" && r.Kind != "show") {
			continue
		}
		fill := x.ServerPosterFill
		if IsBox(r.Instance) {
			fill = x.PosterFill
		}
		if fill == nil {
			continue
		}
		if p := fill(ctx, *r); p != "" {
			r.Poster = p
		}
	}
}

// FillPosters is fillPosters for callers that hold rows from elsewhere (and for tests).
func (x *Index) FillPosters(ctx context.Context, rows []Row) { x.fillPosters(ctx, rows) }
