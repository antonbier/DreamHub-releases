package enrich

import (
	"database/sql"
	"path/filepath"

	"context"
	"errors"
	"github.com/antonbier/DreamHub/backend/internal/dmi"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/tmdb"
	"github.com/antonbier/DreamHub/backend/internal/tmdb/mock"
)

// flaky wraps the mock: it can fail, and it can hold a search until released.
type flaky struct {
	tmdb.Client
	fail  atomic.Bool
	calls atomic.Int64
	gate  chan struct{}
}

func (f *flaky) Search(ctx context.Context, key, title, lang string) ([]tmdb.Result, error) {
	f.calls.Add(1)
	if f.gate != nil {
		<-f.gate
	}
	if f.fail.Load() {
		return nil, errors.New("tmdb unreachable")
	}
	if title == "nothing here" {
		return nil, nil // TMDB knows nothing of it
	}
	return f.Client.Search(ctx, key, title, lang)
}

func TestSharedSearch_CachesHitsAndMissesAndKeepsErrorsOut(t *testing.T) {
	s, _ := newService(t)
	f := &flaky{Client: mock.New()}
	s.TMDB = f
	ctx := context.Background()

	if rs, err := s.Search(ctx, "k", "Tatort", "de-DE"); err != nil || len(rs) == 0 {
		t.Fatalf("first search: %v %v", rs, err)
	}
	s.Search(ctx, "k", "tatort", "de-DE") // the same title, normalised
	if f.calls.Load() != 1 {
		t.Errorf("a stored answer is reused: %d calls", f.calls.Load())
	}
	s.Search(ctx, "k", "Tatort", "en-US") // another language is another answer
	if f.calls.Load() != 2 {
		t.Errorf("the language is part of the key: %d calls", f.calls.Load())
	}
	if rs, _ := s.Search(ctx, "k", "nothing here", "de-DE"); len(rs) != 0 {
		t.Fatalf("unknown title: %v", rs)
	}
	s.Search(ctx, "k", "nothing here", "de-DE")
	if f.calls.Load() != 3 {
		t.Errorf("a miss is stored too: %d calls", f.calls.Load())
	}

	// An error is returned and not stored: the next call asks again.
	f.fail.Store(true)
	if _, err := s.Search(ctx, "k", "Bones", "de-DE"); err == nil {
		t.Fatal("an unreachable TMDB must be an error")
	}
	f.fail.Store(false)
	if rs, err := s.Search(ctx, "k", "Bones", "de-DE"); err != nil || len(rs) == 0 {
		t.Errorf("after the error: %v %v", rs, err)
	}
}

func TestSharedSearch_ServesTheLastGoodAnswerWhenTMDBFails(t *testing.T) {
	s, _ := newService(t)
	f := &flaky{Client: mock.New()}
	s.TMDB = f
	now := time.Now()
	s.Now = func() time.Time { return now }
	ctx := context.Background()
	s.Search(ctx, "k", "Tatort", "de-DE")
	now = now.Add(searchHitTTL + time.Hour) // stale
	f.fail.Store(true)
	rs, err := s.Search(ctx, "k", "Tatort", "de-DE")
	if err != nil || len(rs) == 0 {
		t.Errorf("a stale answer beats an error: %v %v", rs, err)
	}
	if f.calls.Load() != 2 {
		t.Errorf("a stale answer is asked again first: %d calls", f.calls.Load())
	}
}

func TestSharedSearch_IdenticalRequestsShareOneCall(t *testing.T) {
	s, _ := newService(t)
	f := &flaky{Client: mock.New(), gate: make(chan struct{})}
	s.TMDB = f
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Search(context.Background(), "k", "Tatort", "de-DE")
		}()
	}
	time.Sleep(100 * time.Millisecond)
	close(f.gate)
	wg.Wait()
	if f.calls.Load() != 1 {
		t.Errorf("five identical searches made %d calls", f.calls.Load())
	}
}

func TestPluginDataSwitchStopsTheDreamMediaInfoStep(t *testing.T) {
	s, _ := newService(t)
	p := filepath.Join(t.TempDir(), "dreammediainfo.db")
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(`CREATE TABLE media_cache (id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT UNIQUE, title TEXT, type TEXT, data TEXT, ts INTEGER)`)
	db.Exec(`INSERT INTO media_cache (key, title, type, data, ts) VALUES ('nur im plugin_tv', 'Nur im Plugin', 'tv', '{"id":4242,"name":"Nur im Plugin","overview":"vom Plugin","first_air_date":"2001-01-01"}', 1)`)
	db.Close()
	s.DMI = &dmi.Reader{Path: p}
	on := false
	s.PluginData = func(context.Context) bool { return on }
	q := []Query{{Title: "Nur im Plugin", Kind: "tv"}}
	if got := s.Lookup(context.Background(), "", "de-DE", q); got[0] != nil {
		t.Errorf("switched off: the plugin is not asked: %+v", got[0])
	}
	on = true
	if got := s.Lookup(context.Background(), "", "de-DE", q); got[0] == nil || got[0].ID != 4242 {
		t.Errorf("switched on: %+v", got[0])
	}
}

func TestSharedSearch_AccentsAreAnotherQuestion(t *testing.T) {
	s, _ := newService(t)
	f := &flaky{Client: mock.New()}
	s.TMDB = f
	ctx := context.Background()
	s.Search(ctx, "k", "Für Elise", "de-DE")
	s.Search(ctx, "k", "Fur Elise", "de-DE")
	s.Search(ctx, "k", "  für   ELISE ", "de-DE") // the same words, only case and spacing differ
	if f.calls.Load() != 2 {
		t.Errorf("two different questions and one repeat made %d calls, want 2", f.calls.Load())
	}
}

// The id of a plugin is a candidate until TMDB's own record agrees on the year: a picture that belongs to
// another title is not borrowed.
func TestPluginIDNeedsTMDBsRecordToAgree(t *testing.T) {
	s, _ := newService(t)
	p := filepath.Join(t.TempDir(), "dreammediainfo.db")
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(`CREATE TABLE media_cache (id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT UNIQUE, title TEXT, type TEXT, data TEXT, ts INTEGER)`)
	// id 1002 is TMDB's Tatort (1970): the first plugin entry agrees, the second claims another year.
	db.Exec(`INSERT INTO media_cache (key, title, type, data, ts) VALUES ('tatort_tv', 'Tatort', 'tv', '{"id":1002,"name":"Tatort","first_air_date":"1970-11-29","overview":"gleich"}', 1)`)
	db.Exec(`INSERT INTO media_cache (key, title, type, data, ts) VALUES ('anderer titel_tv', 'Anderer Titel', 'tv', '{"id":1002,"name":"Anderer Titel","first_air_date":"1999-01-01","overview":"anderes"}', 1)`)
	db.Close()
	s.DMI = &dmi.Reader{Path: p}
	got := s.Lookup(context.Background(), "k", "de-DE", []Query{{Title: "Tatort", Kind: "tv"}, {Title: "Anderer Titel", Kind: "tv"}})
	if got[0] == nil || got[0].Poster == "" {
		t.Errorf("the agreeing id gets TMDB's picture: %+v", got[0])
	}
	if got[1] == nil || got[1].Overview != "anderes" || got[1].Poster != "" {
		t.Errorf("a disagreeing id keeps the plugin's text and gets no borrowed picture: %+v", got[1])
	}
}

// Same year, another title: the id of a plugin is not enough, TMDB's record must be the title the plugin named.
func TestPluginIDNeedsTheSameNameToo(t *testing.T) {
	s, _ := newService(t)
	p := filepath.Join(t.TempDir(), "dreammediainfo.db")
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(`CREATE TABLE media_cache (id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT UNIQUE, title TEXT, type TEXT, data TEXT, ts INTEGER)`)
	db.Exec(`INSERT INTO media_cache (key, title, type, data, ts) VALUES ('fremder titel_tv', 'Fremder Titel', 'tv', '{"id":1002,"name":"Fremder Titel","first_air_date":"1970-01-01","overview":"anderer Titel, gleiches Jahr"}', 1)`)
	db.Exec(`INSERT INTO media_cache (key, title, type, data, ts) VALUES ('tatort ohne jahr_tv', 'Tatort', 'tv', '{"id":1002,"name":"Tatort","overview":"kein Jahr"}', 1)`)
	db.Close()
	s.DMI = &dmi.Reader{Path: p}
	got := s.Lookup(context.Background(), "k", "de-DE", []Query{{Title: "Fremder Titel", Kind: "tv"}, {Title: "Tatort ohne Jahr", Kind: "tv"}})
	if got[0] == nil || got[0].Poster != "" {
		t.Errorf("the same year is not the same title: %+v", got[0])
	}
	// An unknown year on the plugin's side is fine when the name agrees.
	db2, _ := sql.Open("sqlite", p)
	db2.Exec(`UPDATE media_cache SET key = 'tatort_tv' WHERE key = 'tatort ohne jahr_tv'`)
	db2.Close()
	got = s.Lookup(context.Background(), "k", "de-DE", []Query{{Title: "Tatort", Kind: "tv"}})
	if got[0] == nil || got[0].Poster == "" {
		t.Errorf("an unknown year with the same name: %+v", got[0])
	}
}

// The search key changed (words as written); an answer stored under the old key must not be read for it.
func TestSharedSearch_OldKeyVersionIsNotRead(t *testing.T) {
	s, _ := newService(t)
	f := &flaky{Client: mock.New()}
	s.TMDB = f
	_ = s.Store.PutEnrichment(context.Background(), "tmdbs1|de-DE|fur elise", `[{"kind":"movie","id":7,"title":"Für Elise"}]`, s.now().Unix())
	rs, _ := s.Search(context.Background(), "k", "Fur Elise", "de-DE")
	if f.calls.Load() != 1 {
		t.Errorf("the old stored answer was used: %d calls, %v", f.calls.Load(), rs)
	}
}
