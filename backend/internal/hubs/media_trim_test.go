package hubs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/adscan"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/jobs"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// The queued cut must act on the file that was previewed and confirmed, not on
// whatever is at the path when the job runs (review finding, 2026-12-06).

const trimRec = mock.Root + "Cut Me.ts"

// trimCutter stands in for FFmpeg: it writes the cut file and lets a test
// change the world while the cut "runs".
type trimCutter struct {
	FS    recfs.FS
	cuts  int
	onCut func()
}

func (c *trimCutter) Cut(_ context.Context, src, dst string, _ []adscan.Span, _ float64, _ func(float64)) error {
	c.cuts++
	data, err := c.FS.ReadFile(src)
	if err != nil {
		return err
	}
	if err := c.FS.Create(dst, []byte("trimmed: "+string(data))); err != nil {
		return err
	}
	if c.onCut != nil {
		c.onCut()
	}
	return nil
}

// noTrashFS refuses to rename anything into the trash, as a disk that went
// read-only after the swap would.
type noTrashFS struct{ recfs.FS }

func (f noTrashFS) Rename(from, to string) error {
	if strings.HasSuffix(to, ".ts"+recfs.TrashSuffix) {
		return errors.New("read-only file system")
	}
	return f.FS.Rename(from, to)
}

type trimEnv struct {
	*Media
	mem    *recfs.Mem
	cutter *trimCutter
	q      *jobs.Service
	st     *store.Store
	user   store.User
}

func newTrimEnv(t *testing.T, wrap func(recfs.FS) recfs.FS) *trimEnv {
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
	wc := mock.New()
	var fsys recfs.FS = wc.FS
	if wrap != nil {
		fsys = wrap(fsys)
	}
	cutter := &trimCutter{FS: fsys}
	h := &Media{WC: wc, FS: fsys, Store: st, Trim: cutter,
		Now: func() time.Time { return time.Unix(1790021700, 0) }}
	q := &jobs.Service{Store: st}
	h.RegisterJobs(q)
	h.Plans = plan.NewService(st, h.Now)

	if err := wc.FS.Create(trimRec, []byte("recording")); err != nil {
		t.Fatal(err)
	}
	if err := wc.FS.Create(trimRec+".meta", []byte("1:0:19:283D:3FB:1:C00000:0:0:0:\nCut Me\n")); err != nil {
		t.Fatal(err)
	}
	return &trimEnv{Media: h, mem: wc.FS, cutter: cutter, q: q, st: st, user: user}
}

// run queues a cut of trimRec for the given fingerprint and waits for its end.
func (e *trimEnv) run(t *testing.T, fingerprint string) store.Job {
	t.Helper()
	job, _, err := e.q.Enqueue(context.Background(), JobTrim, trimRec, e.user.ID, trimParams{
		Path: trimRec, Keep: []adscan.Span{{Start: 0, End: 60}}, Duration: 120, Fingerprint: fingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}
	return e.finish(t, job.ID)
}

// Start the worker only after the test has arranged the contents of the
// recording. The bubble joins its housekeeping goroutines before closing SQLite.
func (e *trimEnv) finish(t *testing.T, id int64) (finished store.Job) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		ch, unsub := e.q.Subscribe()
		defer unsub()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go e.q.Run(ctx)
		for j := range ch {
			if j.ID == id && !store.JobActive(j.State) {
				finished = j
				return
			}
		}
	})
	return finished
}

func (e *trimEnv) exists(p string) bool { _, err := e.mem.Lstat(p); return err == nil }

func TestRunTrim_CutsTheConfirmedFile(t *testing.T) {
	e := newTrimEnv(t, nil)
	j := e.run(t, e.filesIdentity([]string{trimRec}))
	if j.State != store.JobDone {
		t.Fatalf("job: %s %s", j.State, j.Error)
	}
	if c, _ := e.mem.ReadFile(trimRec); string(c) != "trimmed: recording" {
		t.Errorf("the cut version should be at the path, got %q", c)
	}
	if !e.exists(mock.Root + "Cut Me - original.ts.trash") {
		t.Error("the original should be in the trash under its '- original' name")
	}
}

func TestRunTrim_RefusesAFileThatChangedBeforeItRan(t *testing.T) {
	e := newTrimEnv(t, nil)
	ctx := httpx.WithUser(t.Context(), e.user)
	if err := e.st.SaveAdScanResult(ctx, trimRec, "", []byte(`{"duration":120}`)); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	body := strings.NewReader(`{"path":"` + trimRec + `","blocks":[{"start":60,"end":120}]}`)
	e.trimPlan(w, httptest.NewRequestWithContext(ctx, "POST", "/", body))
	var preview struct{ Plan plan.Plan }
	if err := json.Unmarshal(w.Body.Bytes(), &preview); err != nil || w.Code != 200 || preview.Plan.ID == "" {
		t.Fatalf("preview: %d %s", w.Code, w.Body)
	}
	if _, err := e.Plans.Apply(ctx, e.user, preview.Plan.ID); err != nil {
		t.Fatal(err)
	}
	queued, err := e.st.ActiveJobs(ctx)
	if err != nil || len(queued) != 1 || queued[0].Kind != JobTrim {
		t.Fatalf("queued cuts: %+v, %v", queued, err)
	}
	// Another recording takes the path after confirmation, before dispatch.
	if err := e.mem.WriteFile(trimRec, []byte("a different, longer recording")); err != nil {
		t.Fatal(err)
	}
	j := e.finish(t, queued[0].ID)
	if j.State != store.JobFailed || j.Error != CodeTrimChanged {
		t.Fatalf("want failed %s, got %s %q", CodeTrimChanged, j.State, j.Error)
	}
	if e.cutter.cuts != 0 {
		t.Error("nothing may be cut from a file that was not confirmed")
	}
	if c, _ := e.mem.ReadFile(trimRec); string(c) != "a different, longer recording" {
		t.Errorf("the other recording must stay as it is, got %q", c)
	}
	if e.exists(mock.Root + "Cut Me - original.ts.trash") {
		t.Error("nothing may be moved to the trash")
	}
}

func TestRunTrim_RefusesAFileReplacedDuringTheCut(t *testing.T) {
	e := newTrimEnv(t, nil)
	e.cutter.onCut = func() {
		if err := e.mem.WriteFile(trimRec, []byte("replaced while it was being cut")); err != nil {
			t.Error(err)
		}
	}
	j := e.run(t, e.filesIdentity([]string{trimRec}))
	if j.State != store.JobFailed || j.Error != CodeTrimChanged {
		t.Fatalf("want failed %s, got %s %q", CodeTrimChanged, j.State, j.Error)
	}
	if c, _ := e.mem.ReadFile(trimRec); string(c) != "replaced while it was being cut" {
		t.Errorf("the replacement must stay in place, got %q", c)
	}
	if e.exists(mock.Root+"Cut Me - original.ts") || e.exists(mock.Root+"Cut Me - original.ts.trash") {
		t.Error("the replacement must not be renamed or trashed")
	}
	if e.exists(trimTemp(mock.Root[:len(mock.Root)-1], "Cut Me")) {
		t.Error("the half-written cut must be removed")
	}
}

func TestRunTrim_SaysWhereTheOriginalIsWhenTheTrashMoveFails(t *testing.T) {
	e := newTrimEnv(t, func(f recfs.FS) recfs.FS { return noTrashFS{f} })
	e.mem.Put(trimRec+".cuts", "original cut list")
	j := e.run(t, e.filesIdentity([]string{trimRec}))
	if j.State != store.JobDone {
		t.Fatalf("the cut itself worked, the job should be done: %s %s", j.State, j.Error)
	}
	if c, _ := e.mem.ReadFile(trimRec); string(c) != "trimmed: recording" {
		t.Errorf("the cut version should be in place, got %q", c)
	}
	if !e.exists(mock.Root + "Cut Me - original.ts") {
		t.Fatal("the original must still be next to the cut version")
	}
	res, ok, err := e.st.AdScanResult(context.Background(), trimRec)
	if err != nil || !ok {
		t.Fatalf("no result stored: %v %v", ok, err)
	}
	var result adscan.Result
	if err := json.Unmarshal(res.Result, &result); err != nil {
		t.Fatal(err)
	}
	if !result.Trimmed || result.OriginalKept != mock.Root+"Cut Me - original.ts" {
		t.Fatalf("unexpected stored result: %+v", result)
	}
	for p, want := range map[string]string{
		result.OriginalKept:           "recording",
		result.OriginalKept + ".cuts": "original cut list",
		result.OriginalKept + ".meta": "1:0:19:283D:3FB:1:C00000:0:0:0:\nCut Me\n",
		trimRec + ".meta":             "1:0:19:283D:3FB:1:C00000:0:0:0:\nCut Me\n",
	} {
		if got, err := e.mem.ReadFile(p); err != nil || string(got) != want {
			t.Errorf("%s: %q, %v; want %q", p, got, err, want)
		}
	}
	if e.exists(trimRec+".cuts") || e.exists(result.OriginalKept+recfs.TrashSuffix) {
		t.Fatal("stale cut list on the edited version or a spurious trash entry")
	}
}
