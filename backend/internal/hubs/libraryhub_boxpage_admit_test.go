package hubs

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
)

type countingBoxes struct {
	*fakeBoxes
	reads atomic.Int32
}

func (c *countingBoxes) LibraryRecordings(ctx context.Context) ([]boxmatch.Recording, bool) {
	c.reads.Add(1)
	return c.fakeBoxes.LibraryRecordings(ctx)
}

// H3 (W2-03): the unmatched route's repair read (a count without a list) uses the same per-box admission as every
// other read of the locations: while one runs, it answers the snapshot there is and starts none of its own.
func TestLibraryBoxLeftoversRepairUsesTheSharedAdmission(t *testing.T) {
	cb := &countingBoxes{fakeBoxes: &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {rec("Eine Sendung", "", 5)}}}}
	e := newBoxEnv(t, cb.fakeBoxes)
	e.hub.Recordings = cb
	var info boxView
	e.get(t, "/api/v1/library/box?box=main", 200, &info) // the first read
	if err := e.hub.Index.SyncBox(context.Background(), "main", boxmatch.Result{Recordings: 1, Unmatched: 1, Reasons: map[string]int{"unknown": 1}}); err != nil {
		t.Fatal(err)
	}
	before := cb.reads.Load()
	if !e.hub.admitRefresh("main") { // a read of the locations runs already
		t.Fatal("admission taken")
	}
	var out struct {
		Items []index.BoxLeft `json:"items"`
		Total int             `json:"total"`
	}
	e.get(t, "/api/v1/library/box/unmatched?box=main", 200, &out)
	if n := cb.reads.Load() - before; n != 0 {
		t.Errorf("%d reads of the locations while another one runs, want 0", n)
	}
	if len(out.Items) != 0 || out.Total != 1 {
		t.Errorf("the available snapshot: %+v", out)
	}
	e.hub.releaseRefresh("main")
	e.get(t, "/api/v1/library/box/unmatched?box=main", 200, &out)
	if len(out.Items) != 1 {
		t.Errorf("after the release the list is filled: %+v", out)
	}
	if e.hub.admitRefresh("main") == false {
		t.Error("the repair did not release the admission")
	}
}
