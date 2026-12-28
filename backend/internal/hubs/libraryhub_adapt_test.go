package hubs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/plex"
)

// The adapters the old hub switches stand on (search palette, start-page
// rows, the batch rename's scan steps), for every kind of server.
func TestLibrarySlotSearchAndRows(t *testing.T) {
	ctx := context.Background()
	for _, c := range libCases() {
		t.Run(c.name, func(t *testing.T) {
			e := newLibEnv(t, []library.Driver{c.driver}, c.cfg)
			slot := c.cfg.Slot
			a := LibrarySlot{Hub: e.hub, Slot: slot}

			// Before the first round nothing has been seen: nothing to offer.
			if got, _ := a.Search(ctx, "a"); len(got) != 0 || len(a.ViewSources()) != 0 {
				t.Fatalf("before the first round: %v %v", got, a.ViewSources())
			}
			e.hub.Refresh(ctx)

			srcs := a.ViewSources()
			if len(srcs) != 2 {
				t.Fatalf("a film and a series library: %+v", srcs)
			}
			for _, s := range srcs {
				if !strings.HasPrefix(s.ID, slot+".library.") || s.Name == "" {
					t.Errorf("the old source id form is kept: %+v", s)
				}
			}

			res, err := a.Search(ctx, "dark")
			if err != nil || len(res) == 0 {
				t.Fatalf("search: %v %v", res, err)
			}
			if !strings.HasPrefix(res[0].Path, "/library/series/") || res[0].Subtitle == "" {
				t.Errorf("a result opens the series page: %+v", res[0])
			}
			if res[0].Kind != "series" {
				t.Errorf("a series hit says its kind (the search page filters by it): %+v", res[0])
			}

			// A library's rows: the old id and the new form give the same.
			secs, _ := e.hub.Index.Sections(ctx, e.instanceID(t, slot))
			var films string
			for _, s := range secs {
				if s.Kind == "movie" {
					films = s.ID
				}
			}
			old, err := a.View(ctx, slot+".library."+films, hub.ViewQuery{}, time.Now())
			if err != nil || len(old) == 0 {
				t.Fatalf("rows: %v %v", old, err)
			}
			for _, it := range old {
				if it.Image == "" || !strings.HasPrefix(it.Path, "/library/film/") || it.Time == 0 {
					t.Fatalf("a row: %+v", it)
				}
			}
			again, err := a.View(ctx, "library."+e.instanceID(t, slot)+"."+films, hub.ViewQuery{}, time.Now())
			if err != nil || len(again) != len(old) {
				t.Fatalf("the form with an instance id: %v %v", again, err)
			}
			if _, err := a.View(ctx, "library.other-id."+films, hub.ViewQuery{}, time.Now()); !errors.Is(err, hub.ErrUnknownSource) {
				t.Errorf("an instance that is not this slot's: %v", err)
			}
			// Newest first.
			for i := 1; i < len(old); i++ {
				if old[i].Time > old[i-1].Time {
					t.Fatalf("rows are newest first")
				}
			}
		})
	}
}

// What the settings choose counts at once, before the index has caught up.
func TestLibrarySlotHonoursTheChoiceOfLibraries(t *testing.T) {
	ctx := context.Background()
	e := newLibEnv(t, []library.Driver{libCases()[0].driver}, plexCfg())
	e.hub.Refresh(ctx)
	a := LibrarySlot{Hub: e.hub, Slot: "plex"}
	all := a.ViewSources()
	if len(all) != 2 {
		t.Fatalf("%+v", all)
	}
	chosen := strings.TrimPrefix(all[0].ID, "plex.library.")
	e.setConfig(plexCfgWith(map[string]bool{chosen: true}))
	if got := a.ViewSources(); len(got) != 1 || got[0].ID != all[0].ID {
		t.Fatalf("one library chosen: %+v", got)
	}
	// And the next round indexes exactly that choice.
	e.hub.Refresh(ctx)
	secs, _ := e.hub.Index.Sections(ctx, e.instanceID(t, "plex"))
	for _, s := range secs {
		want := s.ID == chosen
		if s.Kind == "music" { // until a music library is chosen, all of them count as chosen
			want = true
		}
		if s.Selected != want {
			t.Errorf("section %s selected=%v", s.ID, s.Selected)
		}
	}
}

// The scan steps work before the server has been seen: the slot is bound by
// the call itself. Both servers' errors keep the words the plan knows.
func TestLibrarySlotScanSteps(t *testing.T) {
	ctx := context.Background()
	t.Run("plex", func(t *testing.T) {
		e := newLibEnv(t, []library.Driver{libCases()[0].driver}, plexCfg())
		s := NewPlexScan(e.hub)
		libs, err := s.ScanTargets(ctx, true, true)
		if err != nil || len(libs) != 2 {
			t.Fatalf("a film and a series library, asked before any round: %v %v", libs, err)
		}
		films, err := s.ScanTargets(ctx, false, true)
		if err != nil || len(films) != 1 {
			t.Fatalf("films only: %v %v", films, err)
		}
		if err := s.Scan(ctx, libs); err != nil {
			t.Fatal(err)
		}
	})
	for _, c := range libCases()[1:] {
		t.Run(c.name, func(t *testing.T) {
			e := newLibEnv(t, []library.Driver{c.driver}, c.cfg)
			s := NewJellyfinScan(e.hub)
			kind, err := s.ScanTarget(ctx)
			if err != nil || kind != c.name {
				t.Fatalf("the dialect: %q %v", kind, err)
			}
			if s.TagKind(ctx) != c.name {
				t.Errorf("tag kind %q", s.TagKind(ctx))
			}
			if err := s.Scan(ctx); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("not set up", func(t *testing.T) {
		e := newLibEnv(t, []library.Driver{libCases()[0].driver, libCases()[1].driver})
		if _, err := NewPlexScan(e.hub).ScanTargets(ctx, true, true); !errors.Is(err, errNotConfigured) {
			t.Errorf("plex: %v", err)
		}
		if _, err := NewJellyfinScan(e.hub).ScanTarget(ctx); !errors.Is(err, errNotConfigured) {
			t.Errorf("jellyfin: %v", err)
		}
		if NewJellyfinScan(e.hub).TagKind(ctx) != "" {
			t.Error("no tag kind without a server")
		}
	})
	t.Run("offline", func(t *testing.T) {
		e := newLibEnv(t, []library.Driver{libCases()[0].driver}, plexCfg())
		e.hub.Refresh(ctx)
		e.hub.Instances.Note("plex", plexOffline())
		if _, err := NewPlexScan(e.hub).ScanTargets(ctx, true, true); !errors.Is(err, plex.ErrUnreachable) {
			t.Errorf("within the backoff: %v", err)
		}
	})
}
