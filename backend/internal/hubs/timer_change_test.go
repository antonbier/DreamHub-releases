package hubs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// buggyChangeBox acts like the real box's conflict path: the timer is changed
// in memory, then the call reports a failure. Only the first change fails, so
// the roll-back goes through.
type buggyChangeBox struct {
	*mock.Client
	failed bool
}

func (b *buggyChangeBox) ChangeTimer(ctx context.Context, old webcontrol.TimerRef, t webcontrol.NewTimer) error {
	if err := b.Client.ChangeTimer(ctx, old, t); err != nil {
		return err
	}
	if !b.failed {
		b.failed = true
		return &webcontrol.RejectedError{Op: "timerchange", Text: "Conflicting Timer(s) detected!"}
	}
	return nil
}

// silentBox says yes but changes nothing.
type silentBox struct{ *mock.Client }

func (silentBox) ChangeTimer(context.Context, webcontrol.TimerRef, webcontrol.NewTimer) error {
	return nil
}

var _ = errors.Is

func changeEnv(t *testing.T, wc webcontrol.Client) (*Timer, store.User, *plan.Service) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	user, _ := st.EnsureDefaultUser(context.Background())
	now := func() time.Time { return mock.Evening.Add(18 * time.Hour) }
	plans := plan.NewService(st, now)
	return &Timer{WC: wc, Plans: plans, Now: now}, user, plans
}

func changeRef() webcontrol.TimerRef {
	return webcontrol.TimerRef{ServiceReference: "1:0:19:2EE3:441:1:C00000:0:0:0:", Begin: mock.Evening.Add(20*time.Hour + 15*time.Minute).Unix(), End: mock.Evening.Add(21*time.Hour + 15*time.Minute).Unix()}
}

func planChangeVia(t *testing.T, h *Timer, user store.User, body map[string]any) (int, string) {
	t.Helper()
	b, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/", strings.NewReader(string(b))).WithContext(httpx.WithUser(context.Background(), user))
	h.planChange(rec, req)
	var out struct {
		Plan struct{ ID string } `json:"plan"`
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out.Plan.ID + "|" + rec.Body.String()
}

func changeBody(ref webcontrol.TimerRef, change map[string]any) map[string]any {
	return map[string]any{"serviceReference": ref.ServiceReference, "begin": ref.Begin, "end": ref.End, "change": change}
}

func TestTimerChange_ChangesAndReadsBack(t *testing.T) {
	box := mock.New()
	h, user, plans := changeEnv(t, box)
	ref := changeRef()
	code, out := planChangeVia(t, h, user, changeBody(ref, map[string]any{"name": "Renamed", "end": ref.End + 600, "afterEvent": "1"}))
	if code != http.StatusOK {
		t.Fatalf("plan: %d %s", code, out)
	}
	if _, err := plans.Apply(context.Background(), user, strings.SplitN(out, "|", 2)[0]); err != nil {
		t.Fatal(err)
	}
	timers, _ := box.TimerList(context.Background())
	got, ok := findTimer(timers, webcontrol.TimerRef{ServiceReference: ref.ServiceReference, Begin: ref.Begin, End: ref.End + 600})
	if !ok || got.Name != "Renamed" || got.AfterEvent != "1" || len(timers) != 2 {
		t.Errorf("timer not changed in place: %+v %v (%d timers)", got, ok, len(timers))
	}
}

func TestTimerChange_RestoresAHalfChangedTimer(t *testing.T) {
	box := &buggyChangeBox{Client: mock.New()}
	h, user, plans := changeEnv(t, box)
	ref := changeRef()
	_, out := planChangeVia(t, h, user, changeBody(ref, map[string]any{"name": "Renamed", "begin": ref.Begin + 300}))
	_, err := plans.Apply(context.Background(), user, strings.SplitN(out, "|", 2)[0])
	var f *plan.Failure
	if !errors.As(err, &f) || f.Code != CodeTimerChangeRestored {
		t.Fatalf("want %s, got %v", CodeTimerChangeRestored, err)
	}
	timers, _ := box.TimerList(context.Background())
	got, ok := findTimer(timers, ref)
	if !ok || got.Name == "Renamed" || len(timers) != 2 {
		t.Errorf("the half-changed timer must be put back: %+v %v", got, ok)
	}
}

func TestTimerChange_NoticesASilentNoOp(t *testing.T) {
	h, user, plans := changeEnv(t, silentBox{mock.New()})
	ref := changeRef()
	_, out := planChangeVia(t, h, user, changeBody(ref, map[string]any{"name": "Renamed"}))
	_, err := plans.Apply(context.Background(), user, strings.SplitN(out, "|", 2)[0])
	var f *plan.Failure
	if !errors.As(err, &f) || f.Code != CodeTimerChangeRestored {
		t.Fatalf("a change that is not in the list must fail, got %v", err)
	}
}

func TestTimerChange_Refusals(t *testing.T) {
	box := mock.New()
	h, user, _ := changeEnv(t, box)
	ref := changeRef()
	for name, tc := range map[string]struct {
		change map[string]any
		want   int
	}{
		"nothing changes":   {map[string]any{"name": box1Name(t, box, ref)}, http.StatusConflict},
		"end before start":  {map[string]any{"end": ref.Begin - 60}, http.StatusBadRequest},
		"empty name":        {map[string]any{"name": "  "}, http.StatusBadRequest},
		"bad after event":   {map[string]any{"afterEvent": "7"}, http.StatusBadRequest},
		"start in the past": {map[string]any{"begin": mock.Evening.Unix(), "end": ref.End}, http.StatusConflict},
		"bad repeat mask":   {map[string]any{"repeated": 200}, http.StatusBadRequest},
	} {
		code, out := planChangeVia(t, h, user, changeBody(ref, tc.change))
		if code != tc.want {
			t.Errorf("%s: %d %s", name, code, out)
		}
	}
	if code, _ := planChangeVia(t, h, user, changeBody(webcontrol.TimerRef{ServiceReference: ref.ServiceReference, Begin: 5, End: 6}, map[string]any{"name": "x"})); code != http.StatusNotFound {
		t.Errorf("an unknown timer is 404, got %d", code)
	}
}

func box1Name(t *testing.T, box *mock.Client, ref webcontrol.TimerRef) string {
	timers, _ := box.TimerList(context.Background())
	got, _ := findTimer(timers, ref)
	return got.Name
}
