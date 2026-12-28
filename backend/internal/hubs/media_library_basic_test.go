package hubs

import (
	"context"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// A Basic box (DreamHub is not on it) is read through WebControl's movie
// list: titles, guide text, size and length come, the play position of the
// box's own player and a per-recording length from an access-point list do
// not. What is missing stays unknown; nothing is invented.
func TestLibraryRecordingsOfABasicBoxLackTheFieldsOnlyTheMachineHas(t *testing.T) {
	h := &Media{WC: mock.New()}
	ctx := box.WithRemote(box.With(context.Background(), "second"))
	recs, ok := h.LibraryRecordings(ctx)
	if !ok || len(recs) == 0 {
		t.Fatalf("a Basic box was not read: ok=%v recs=%d", ok, len(recs))
	}
	for _, r := range recs {
		if r.Title == "Mias Mantel.mkv" {
			t.Fatalf("a copied file that is no recording was listed: %+v", r)
		}
		if r.Resume != 0 || r.Length != 0 {
			t.Fatalf("a Basic box has no play position or measured length: %+v", r)
		}
	}
	got := recs[0]
	if got.Title != "Inselherz International" || got.Duration != 103*time.Minute+16*time.Second || got.Size == 0 || got.Time == 0 {
		t.Fatalf("the fields WebControl has were not read: %+v", got)
	}
	// Neither seen nor started: the box cannot say.
	seen, started := boxState(index.BoxRec{Path: got.Path, Resume: int64(got.Resume / time.Second), Length: int64(got.Length / time.Second)}, nil)
	if seen || started != 0 {
		t.Fatalf("a recording the box cannot report on counts as seen=%v started=%d", seen, started)
	}
}
