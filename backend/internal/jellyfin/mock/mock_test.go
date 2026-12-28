package mock

import (
	"context"
	"errors"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
)

var conn = jellyfin.Conn{URL: URL, APIKey: APIKey, UserID: UserID}

func TestFixtureIDsAreValidJellyfinIDs(t *testing.T) {
	c := New()
	for id := range c.items {
		if !jellyfin.ValidID(id) {
			t.Errorf("fixture id %q would be refused by the real client", id)
		}
	}
	for _, id := range []string{MoviesLibrary, SeriesLibrary, MusicLibrary, UserID, OtherUserID} {
		if !jellyfin.ValidID(id) {
			t.Errorf("id %q is not valid", id)
		}
	}
}

func TestOfflineWrongKeyAndUser(t *testing.T) {
	ctx := context.Background()
	c := New()
	c.Offline = true
	if _, err := c.PublicInfo(ctx, URL); !errors.Is(err, jellyfin.ErrUnreachable) {
		t.Errorf("offline public info: %v", err)
	}
	if _, err := c.Libraries(ctx, conn); !errors.Is(err, jellyfin.ErrUnreachable) {
		t.Errorf("offline libraries: %v", err)
	}
	c.Offline = false
	bad := conn
	bad.APIKey = "nope"
	if _, err := c.Items(ctx, bad, MoviesLibrary); !errors.Is(err, jellyfin.ErrUnauthorized) {
		t.Errorf("wrong key: %v", err)
	}
	bad = conn
	bad.UserID = "99999999999999999999999999999999"
	if _, err := c.Items(ctx, bad, MoviesLibrary); !errors.Is(err, jellyfin.ErrNotFound) {
		t.Errorf("unknown user: %v", err)
	}
}

func TestLibrariesAndItems(t *testing.T) {
	ctx := context.Background()
	c := New()
	libs, _ := c.Libraries(ctx, conn)
	if len(libs) != 3 || libs[2].Kind != "music" {
		t.Fatalf("libraries: %+v", libs)
	}
	films, _ := c.Items(ctx, conn, MoviesLibrary)
	if len(films) != 6 {
		t.Fatalf("films: %d", len(films))
	}
	series, _ := c.Items(ctx, conn, SeriesLibrary)
	if len(series) != 1 || series[0].LeafCount != 6 || series[0].ViewedLeafCount != 3 || series[0].Watched() {
		t.Fatalf("series: %+v", series)
	}
	seasons, _ := c.Children(ctx, conn, SeriesID)
	if len(seasons) != 2 || !seasons[0].Watched() || seasons[1].Watched() {
		t.Fatalf("seasons: %+v", seasons)
	}
}

func TestSetWatchedCascadesAndContinue(t *testing.T) {
	ctx := context.Background()
	c := New()
	cont, _ := c.Continue(ctx, conn)
	if len(cont) != 2 || cont[0].ID != MovieID(2) || cont[1].ID != EpisodeID(2, 1) {
		t.Fatalf("continue: %+v", cont)
	}
	if err := c.SetWatched(ctx, conn, SeriesID, true); err != nil {
		t.Fatal(err)
	}
	s, _ := c.Item(ctx, conn, SeriesID)
	if !s.Watched() || s.ViewedLeafCount != 6 {
		t.Fatalf("a series marked watched is watched all through: %+v", s)
	}
	if err := c.SetWatched(ctx, conn, MovieID(2), true); err != nil {
		t.Fatal(err)
	}
	m, _ := c.Item(ctx, conn, MovieID(2))
	if !m.Played || m.ViewOffset != 0 {
		t.Errorf("watching a film clears its resume position: %+v", m)
	}
	if err := c.SetWatched(ctx, conn, "99999999999999999999999999999999", true); !errors.Is(err, jellyfin.ErrNotFound) {
		t.Errorf("unknown item: %v", err)
	}
	if len(c.Watched) != 2 {
		t.Errorf("recorded: %v", c.Watched)
	}
}

func TestImageOpenReportScan(t *testing.T) {
	ctx := context.Background()
	c := New()
	b, ct, err := c.Image(ctx, conn, MovieID(1), jellyfin.ImagePrimary, 300, 450)
	if err != nil || len(b) == 0 || ct != "image/jpeg" {
		t.Fatalf("image: %d %q %v", len(b), ct, err)
	}
	resp, err := c.Open(ctx, conn, MovieID(1), MovieID(1), "bytes=0-")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("open: %v", err)
	}
	resp.Body.Close()
	if _, err := c.Open(ctx, conn, "99999999999999999999999999999999", "", ""); !errors.Is(err, jellyfin.ErrNotFound) {
		t.Errorf("open unknown: %v", err)
	}
	if err := c.Report(ctx, conn, jellyfin.StateStart, jellyfin.PlayEvent{ItemID: MovieID(1)}); err != nil {
		t.Fatal(err)
	}
	if got := c.ReportSnapshot(); len(got) != 1 || got[0].State != jellyfin.StateStart {
		t.Errorf("reports: %+v", got)
	}
	if err := c.Scan(ctx, conn); err != nil || c.Scans != 1 {
		t.Errorf("scan: %v %d", err, c.Scans)
	}
}

var embyConn = jellyfin.Conn{URL: EmbyURL, APIKey: EmbyAPIKey, UserID: UserID, Kind: jellyfin.ServerEmby}

func TestEmbyFixturesAreValidIDsAndTheSameLibrary(t *testing.T) {
	ctx := context.Background()
	c := NewEmby()
	for id := range c.items {
		if !jellyfin.ValidID(id) {
			t.Errorf("fixture id %q would be refused by the real client", id)
		}
	}
	films, err := c.Items(ctx, embyConn, EmbyMoviesLibrary)
	if err != nil || len(films) != 6 || films[0].ID != EmbyMovieID(1) || films[0].Media[0].ID != "mediasource_"+EmbyMovieID(1) {
		t.Fatalf("films: %+v %v", films, err)
	}
	series, _ := c.Items(ctx, embyConn, EmbySeriesLibrary)
	if len(series) != 1 || series[0].LeafCount != 6 || series[0].ViewedLeafCount != 3 {
		t.Fatalf("series: %+v", series)
	}
	cont, _ := c.Continue(ctx, embyConn)
	if len(cont) != 2 || cont[0].ID != EmbyMovieID(2) || cont[1].ID != EmbyEpisodeID(2, 1) {
		t.Fatalf("continue: %+v", cont)
	}
}

func TestEmbyIdentityAndDialect(t *testing.T) {
	ctx := context.Background()
	e := NewEmby()
	info, err := e.PublicInfo(ctx, EmbyURL)
	if err != nil || info.Kind != jellyfin.ServerEmby || info.Product != "" {
		t.Fatalf("emby public info: %+v %v", info, err)
	}
	if jellyfin.DetectKind(info.Product) != jellyfin.ServerEmby {
		t.Error("the mock's Emby must be detected as Emby")
	}
	if info, _ := New().PublicInfo(ctx, URL); jellyfin.DetectKind(info.Product) != jellyfin.ServerJellyfin || info.Kind != jellyfin.ServerJellyfin {
		t.Errorf("the mock's Jellyfin must be detected as Jellyfin: %+v", info)
	}
	// Each server answers only its own address, key and dialect.
	if _, err := e.Items(ctx, conn, EmbyMoviesLibrary); !errors.Is(err, jellyfin.ErrUnreachable) {
		t.Errorf("the Jellyfin address on the Emby mock: %v", err)
	}
	wrong := embyConn
	wrong.Kind = ""
	if _, err := e.Items(ctx, wrong, EmbyMoviesLibrary); !errors.Is(err, jellyfin.ErrNotJellyfinAnswer) {
		t.Errorf("Jellyfin's dialect on Emby: %v", err)
	}
	wrong = embyConn
	wrong.APIKey = APIKey
	if _, err := e.Items(ctx, wrong, EmbyMoviesLibrary); !errors.Is(err, jellyfin.ErrUnauthorized) {
		t.Errorf("Jellyfin's key on Emby: %v", err)
	}
	wrong = conn
	wrong.Kind = jellyfin.ServerEmby
	if _, err := New().Items(ctx, wrong, MoviesLibrary); !errors.Is(err, jellyfin.ErrNotJellyfinAnswer) {
		t.Errorf("Emby's dialect on Jellyfin: %v", err)
	}
}
