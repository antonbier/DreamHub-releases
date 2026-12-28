package hubs

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/adscan"
	"github.com/antonbier/DreamHub/backend/internal/events"
	"github.com/antonbier/DreamHub/backend/internal/jobs"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

const (
	autoTatort = mock.Root + "Tatort/20260920 2015 - Das Erste HD - Tatort_ Borowski und das Haus am Meer.ts"
	autoBauer  = mock.Root + "20260608 2048 - RTL Television - Inselherz International.ts"
	autoSref   = "1:0:19:283D:3FB:1:C00000:0:0:0:"
)

// autoEnv is a MediaHub on the mock box with its settings, store and queue,
// the clock three hours after the Tatort recording began.
type autoEnv struct {
	*Media
	q    *jobs.Service
	st   *store.Store
	user store.User
	svc  *settings.Service
}

func newAutoEnv(t *testing.T) *autoEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	user, err := st.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reg := settings.NewRegistry()
	if err := reg.Register(MediaSettingsSection()); err != nil {
		t.Fatal(err)
	}
	svc, err := settings.NewService(ctx, st, reg)
	if err != nil {
		t.Fatal(err)
	}
	wc := mock.New()
	h := &Media{WC: wc, FS: wc.FS, Settings: svc, Store: st, AdScan: adscan.Synthetic{},
		Now: func() time.Time { return time.Unix(1790021700, 0).Add(3 * time.Hour) }}
	q := &jobs.Service{Store: st}
	h.RegisterJobs(q)
	return &autoEnv{Media: h, q: q, st: st, user: user, svc: svc}
}

func (e *autoEnv) mode(t *testing.T, v string) {
	t.Helper()
	raw := map[string]json.RawMessage{KeyAutoAds: json.RawMessage(`"` + v + `"`)}
	if err := e.svc.Update(context.Background(), e.user, raw); err != nil {
		t.Fatal(err)
	}
}

func (e *autoEnv) learned(t *testing.T, sref string) {
	t.Helper()
	if err := e.st.SaveAdScanLogo(context.Background(), sref, json.RawMessage(`{}`), "test"); err != nil {
		t.Fatal(err)
	}
}

func (e *autoEnv) queued(t *testing.T) []string {
	t.Helper()
	active, err := e.st.ActiveJobs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, j := range active {
		keys = append(keys, j.Key)
	}
	return keys
}

func TestAutoAds_OffByDefaultQueuesNothing(t *testing.T) {
	e := newAutoEnv(t)
	e.learned(t, autoSref)
	e.autoAdSweep(context.Background(), nil)
	if q := e.queued(t); len(q) != 0 {
		t.Errorf("queued while off: %v", q)
	}
}

func TestAutoAds_QueuesARecentRecordingWithALearnedLogoOnce(t *testing.T) {
	e := newAutoEnv(t)
	e.mode(t, AutoAdsSuggest)
	e.learned(t, autoSref)
	e.learned(t, "1:0:19:2EE3:441:1:C00000:0:0:0:") // Bauer's channel, but its recording is months old
	e.autoAdSweep(context.Background(), nil)
	if q := e.queued(t); len(q) != 1 || q[0] != autoTatort {
		t.Fatalf("queued: %v", q)
	}
	// the job is the automatic kind
	active, _ := e.st.ActiveJobs(context.Background())
	var p adScanParams
	json.Unmarshal(active[0].Params, &p)
	if !p.Auto {
		t.Errorf("params: %+v", p)
	}
	// a second sweep does not queue it again, even if the first job failed
	e.autoAdSweep(context.Background(), nil)
	if q := e.queued(t); len(q) != 1 {
		t.Errorf("queued twice: %v", q)
	}
}

func TestAutoAds_NeedsALearnedLogoForTheChannel(t *testing.T) {
	e := newAutoEnv(t)
	e.mode(t, AutoAdsSuggest)
	e.learned(t, "1:0:19:FFFF:FFF:1:C00000:0:0:0:") // some other channel
	e.autoAdSweep(context.Background(), nil)
	if q := e.queued(t); len(q) != 0 {
		t.Errorf("a channel without a learned logo was queued: %v", q)
	}
}

func TestAutoAds_SkipsWhatWasAnalysedAlready(t *testing.T) {
	e := newAutoEnv(t)
	e.mode(t, AutoAdsSuggest)
	e.learned(t, autoSref)
	if err := e.st.SaveAdScanResult(context.Background(), autoTatort, autoSref, json.RawMessage(`{"blocks":[]}`)); err != nil {
		t.Fatal(err)
	}
	e.autoAdSweep(context.Background(), nil)
	if q := e.queued(t); len(q) != 0 {
		t.Errorf("queued again: %v", q)
	}
}

func TestAutoAds_AnAutomaticRunWithoutALogoDoesNotLearnOne(t *testing.T) {
	e := newAutoEnv(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done, cancel := e.q.Subscribe()
	defer cancel()
	go e.q.Run(ctx)
	if _, _, err := e.q.Enqueue(ctx, JobAdScan, autoTatort, 0, adScanParams{Path: autoTatort, Auto: true}); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(10 * time.Second)
	for {
		select {
		case j := <-done:
			if j.State == store.JobQueued || j.State == store.JobRunning {
				continue
			}
			if j.State != store.JobFailed || j.Error != "adscan_no_logo" {
				t.Fatalf("job ended %s / %q", j.State, j.Error)
			}
			if _, ok, _ := e.st.AdScanLogo(ctx, autoSref); ok {
				t.Error("a logo was learned unasked")
			}
			return
		case <-deadline:
			t.Fatal("the job did not end")
		}
	}
}

func TestAutoAds_AnnouncesWhatItFoundButNotNothing(t *testing.T) {
	e := newAutoEnv(t)
	e.Bus = events.NewBus(e.st, nil)
	ctx := context.Background()
	e.announceAds(ctx, autoTatort, adscan.Result{})
	if n, _ := e.st.Notifications(ctx, e.user.ID, 10, false); len(n) != 0 {
		t.Fatalf("an empty finding was announced: %+v", n)
	}
	e.announceAds(ctx, autoTatort, adscan.Result{Blocks: []adscan.Block{
		{Span: adscan.Span{Start: 600, End: 900}}, {Span: adscan.Span{Start: 1800, End: 2040}}}})
	n, _ := e.st.Notifications(ctx, e.user.ID, 10, false)
	if len(n) != 1 || n[0].Key != events.MediaAdsFound {
		t.Fatalf("notifications: %+v", n)
	}
	var params map[string]any
	json.Unmarshal(n[0].Params, &params)
	if params["count"] != float64(2) || params["minutes"] != float64(9) || params["name"] == "" {
		t.Errorf("params: %v", params)
	}
}
