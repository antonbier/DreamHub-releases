package capability

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
)

func fake(id string, fn ReadFunc) Entry {
	return Entry{
		ID: id, Kind: Read, Hub: "core", Title: "Fake", Description: "A fake read capability.",
		Perm: perm.Watch, Read: fn,
		Input: &Schema{Type: Object, Properties: map[string]*Schema{
			"q":    {Type: String, MaxLength: 5},
			"mode": {Type: String, MaxLength: 10, Enum: []string{"a", "b"}},
			"n":    {Type: Integer, Min: Num(1), Max: Num(10)},
		}, Required: nil},
	}
}

func viewer() Caller { return Caller{Key: "t1", Perms: perm.Set{perm.Watch: true}} }

func code(err error) string {
	var ce *Error
	if errors.As(err, &ce) {
		return ce.Code
	}
	return ""
}

func TestCallWithPermissionAndLimits(t *testing.T) {
	r := NewRegistry()
	r.MustRegister(fake("disk.free", func(_ context.Context, _ Caller, in In) (Out, error) {
		rows := make([]any, 80)
		for i := range rows {
			rows[i] = map[string]any{"i": i}
		}
		return Out{Rows: rows[in.Offset:]}, nil
	}))
	res, err := r.Call(context.Background(), viewer(), "disk.free", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != DefaultMaxRows || !res.Truncated || res.Next != "n:50" {
		t.Fatalf("rows=%d truncated=%v next=%q", len(res.Rows), res.Truncated, res.Next)
	}
	res, err = r.Call(context.Background(), viewer(), "disk.free", []byte(`{"cursor":"n:50"}`))
	if err != nil || len(res.Rows) != 30 || res.Truncated || res.Next != "" {
		t.Fatalf("second page: %v %d %+v", err, len(res.Rows), res)
	}
	if _, err := r.Call(context.Background(), Caller{Perms: perm.Set{}}, "disk.free", nil); code(err) != CodeForbidden {
		t.Fatalf("want forbidden, got %v", err)
	}
}

func TestRegisterRefusals(t *testing.T) {
	r := NewRegistry()
	fn := func(context.Context, Caller, In) (Out, error) { return Out{}, nil }
	r.MustRegister(fake("disk.free", fn))
	if r.Register(fake("disk.free", fn)) == nil {
		t.Error("duplicate id accepted")
	}
	for _, id := range []string{"Disk.free", "disk", "disk free", ".x", "disk.", "1a.b"} {
		if r.Register(fake(id, fn)) == nil {
			t.Errorf("id %q accepted", id)
		}
	}
	e := fake("a.b", nil)
	if r.Register(e) == nil {
		t.Error("read without function accepted")
	}
	e = fake("a.c", fn)
	e.Input.Properties["q"].MaxLength = 0
	if r.Register(e) == nil {
		t.Error("unbounded input string accepted")
	}
	e = fake("a.d", fn)
	e.Kind = Plan
	if r.Register(e) == nil {
		t.Error("plan with read function accepted")
	}
	e = fake("a.e", nil)
	e.Kind = Plan
	if r.Register(e) == nil {
		t.Error("plan without plan function accepted")
	}
	e = fake("a.f", fn)
	e.Plan = func(context.Context, Caller, map[string]any) (plan.Plan, error) { return plan.Plan{}, nil }
	if r.Register(e) == nil {
		t.Error("read with plan function accepted")
	}
}

func TestIDsAreSortedAndStable(t *testing.T) {
	r := NewRegistry()
	fn := func(context.Context, Caller, In) (Out, error) { return Out{}, nil }
	for _, id := range []string{"timers.next", "disk.free", "guide.search"} {
		r.MustRegister(fake(id, fn))
	}
	var got []string
	for _, e := range r.List() {
		got = append(got, e.ID)
	}
	if strings.Join(got, ",") != "disk.free,guide.search,timers.next" {
		t.Fatal(got)
	}
}

func TestInputIsStrict(t *testing.T) {
	r := NewRegistry()
	r.MustRegister(fake("a.b", func(context.Context, Caller, In) (Out, error) { return Out{}, nil }))
	bad := []string{
		`{"x":1}`, `{"q":"toolong"}`, `{"mode":"c"}`, `{"n":0}`, `{"n":11}`, `{"n":1.5}`,
		`{"q":1}`, `[]`, `{"q":"a"} {}`, `not json`, `{"cursor":"zzz"}`,
	}
	for _, in := range bad {
		if _, err := r.Call(context.Background(), viewer(), "a.b", []byte(in)); code(err) != CodeInvalid {
			t.Errorf("%s: want invalid_input, got %v", in, err)
		}
	}
	if _, err := r.Call(context.Background(), viewer(), "a.b", []byte(`{"q":"ab","mode":"a","n":3}`)); err != nil {
		t.Fatal(err)
	}
}

func TestAllowListAndSensitive(t *testing.T) {
	r := NewRegistry()
	fn := func(context.Context, Caller, In) (Out, error) { return Out{}, nil }
	r.MustRegister(fake("a.b", fn))
	s := fake("a.history", fn)
	s.Sensitive = true
	r.MustRegister(s)
	c := viewer()
	c.Allowed = func(id string) bool { return id != "a.b" }
	if _, err := r.Call(context.Background(), c, "a.b", nil); code(err) != CodeForbidden {
		t.Error("allow-list ignored")
	}
	if _, err := r.Call(context.Background(), viewer(), "a.history", nil); code(err) != CodeForbidden {
		t.Error("sensitive capability reachable without opt-in")
	}
	c = viewer()
	c.Sensitive = true
	if _, err := r.Call(context.Background(), c, "a.history", nil); err != nil {
		t.Error(err)
	}
}

func TestNonReadAndUnknownAndUnavailable(t *testing.T) {
	r := NewRegistry()
	p := fake("timer.create", nil)
	p.Kind = Plan
	p.Plan = func(context.Context, Caller, map[string]any) (plan.Plan, error) { return plan.Plan{ID: "p1"}, nil }
	r.MustRegister(p)
	if _, err := r.Call(context.Background(), viewer(), "timer.create", nil); code(err) != CodeNotCallable {
		t.Errorf("plan callable as read: %v", err)
	}
	if _, err := r.Call(context.Background(), viewer(), "no.such", nil); code(err) != CodeUnknown {
		t.Error("unknown id")
	}
	r.MustRegister(fake("a.b", func(context.Context, Caller, In) (Out, error) { return Out{}, nil }))
	r.Available = func(Entry) (bool, string) { return false, "Plex is switched off" }
	if _, err := r.Call(context.Background(), viewer(), "a.b", nil); code(err) != CodeUnavailable {
		t.Error("unavailable hub still callable")
	}
}

func TestByteLimitCutsRowsAndSaysSo(t *testing.T) {
	r := NewRegistry()
	e := fake("a.b", func(context.Context, Caller, In) (Out, error) {
		rows := make([]any, 40)
		for i := range rows {
			rows[i] = map[string]any{"t": strings.Repeat("x", 100)}
		}
		return Out{Rows: rows}, nil
	})
	e.Limits.MaxBytes = 1000
	r.MustRegister(e)
	res, err := r.Call(context.Background(), viewer(), "a.b", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Truncated || len(res.Rows) >= 40 || len(res.Rows) == 0 || res.Next == "" || size(res) > 1000 {
		t.Fatalf("rows=%d size=%d %+v", len(res.Rows), size(res), res.Truncated)
	}
}

func TestSecretsAreRedacted(t *testing.T) {
	r := NewRegistry()
	e := fake("a.b", func(context.Context, Caller, In) (Out, error) {
		return Out{
			Data: map[string]any{"name": "box", "key": "s3cret"},
			Rows: []any{map[string]any{"id": 1, "token": "dh_x"}},
		}, nil
	})
	e.Output = &Schema{Type: Object, Properties: map[string]*Schema{
		"data": {Type: Object, Properties: map[string]*Schema{"name": {Type: String}, "key": {Type: String, Secret: true}}},
		"rows": {Type: Array, Items: &Schema{Type: Object, Properties: map[string]*Schema{"id": {Type: Integer}, "token": {Type: String, Secret: true}}}},
	}}
	r.MustRegister(e)
	res, err := r.Call(context.Background(), viewer(), "a.b", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, has := res.Data.(map[string]any)["key"]; has {
		t.Error("secret in data")
	}
	if _, has := res.Rows[0].(map[string]any)["token"]; has {
		t.Error("secret in row")
	}
	if res.Data.(map[string]any)["name"] != "box" {
		t.Error("non-secret dropped")
	}
}

func TestMinIntervalAndTimeout(t *testing.T) {
	r := NewRegistry()
	now := time.Unix(1000, 0)
	r.now = func() time.Time { return now }
	e := fake("a.b", func(context.Context, Caller, In) (Out, error) { return Out{}, nil })
	e.Limits.MinInterval = time.Minute
	r.MustRegister(e)
	if _, err := r.Call(context.Background(), viewer(), "a.b", nil); err != nil {
		t.Fatal(err)
	}
	_, err := r.Call(context.Background(), viewer(), "a.b", nil)
	var ce *Error
	if !errors.As(err, &ce) || ce.Code != CodeRateLimited || ce.RetryAfter != time.Minute {
		t.Fatalf("got %v", err)
	}
	other := viewer()
	other.Key = "t2"
	if _, err := r.Call(context.Background(), other, "a.b", nil); err != nil {
		t.Error("limit is per caller")
	}
	now = now.Add(time.Minute)
	if _, err := r.Call(context.Background(), viewer(), "a.b", nil); err != nil {
		t.Error(err)
	}

	slow := fake("a.slow", func(ctx context.Context, _ Caller, _ In) (Out, error) {
		<-ctx.Done()
		return Out{}, ctx.Err()
	})
	slow.Limits.Timeout = 20 * time.Millisecond
	r.MustRegister(slow)
	if _, err := r.Call(context.Background(), viewer(), "a.slow", nil); code(err) != CodeTimeout {
		t.Errorf("want timeout, got %v", err)
	}
}

func TestFunctionErrorsDoNotLeak(t *testing.T) {
	r := NewRegistry()
	r.MustRegister(fake("a.b", func(context.Context, Caller, In) (Out, error) {
		return Out{}, errors.New("dial tcp 192.168.1.5: password=hunter2")
	}))
	_, err := r.Call(context.Background(), viewer(), "a.b", nil)
	if code(err) != CodeFailed || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("got %v", err)
	}
}

func fakePlan(id string, fn PlanFunc) Entry {
	e := fake(id, nil)
	e.Kind = Plan
	e.Plan = fn
	return e
}

func TestPlanChecksLikeCallAndOnlyRunsPlanEntries(t *testing.T) {
	r := NewRegistry()
	ran := 0
	r.MustRegister(fakePlan("a.plan", func(_ context.Context, _ Caller, args map[string]any) (plan.Plan, error) {
		ran++
		return plan.Plan{ID: "p1", Action: "a.plan"}, nil
	}))
	r.MustRegister(fake("a.read", func(context.Context, Caller, In) (Out, error) { return Out{}, nil }))
	ctx := context.Background()

	p, err := r.Plan(ctx, viewer(), "a.plan", []byte(`{"q":"x"}`))
	if err != nil || p.ID != "p1" || ran != 1 {
		t.Fatalf("plan = %+v, %v (ran %d)", p, err, ran)
	}
	if _, err := r.Plan(ctx, viewer(), "a.read", nil); code(err) != CodeNotCallable {
		t.Errorf("a read capability ran as a plan: %v", err)
	}
	if _, err := r.Plan(ctx, viewer(), "no.such", nil); code(err) != CodeUnknown {
		t.Errorf("unknown: %v", err)
	}
	if _, err := r.Plan(ctx, Caller{Key: "n"}, "a.plan", nil); code(err) != CodeForbidden {
		t.Errorf("no permission: %v", err)
	}
	c := viewer()
	c.Allowed = func(string) bool { return false }
	if _, err := r.Plan(ctx, c, "a.plan", nil); code(err) != CodeForbidden {
		t.Errorf("not on the token's list: %v", err)
	}
	if _, err := r.Plan(ctx, viewer(), "a.plan", []byte(`{"unknown":1}`)); code(err) != CodeInvalid {
		t.Errorf("unknown field: %v", err)
	}
	if _, err := r.Plan(ctx, viewer(), "a.plan", []byte(`{"cursor":"n:1"}`)); code(err) != CodeInvalid {
		t.Errorf("cursor is for reads only: %v", err)
	}
	if ran != 1 {
		t.Errorf("the builder ran %d times; refused calls must not reach it", ran)
	}
	r.Available = func(Entry) (bool, string) { return false, "off" }
	if _, err := r.Plan(ctx, viewer(), "a.plan", nil); code(err) != CodeUnavailable {
		t.Errorf("unavailable: %v", err)
	}
}

func TestPlanErrorsAndTimeout(t *testing.T) {
	r := NewRegistry()
	r.MustRegister(fakePlan("a.conflict", func(context.Context, Caller, map[string]any) (plan.Plan, error) {
		return plan.Plan{}, &Error{Code: CodeConflict, Message: "timer_not_found: gone"}
	}))
	r.MustRegister(fakePlan("a.boom", func(context.Context, Caller, map[string]any) (plan.Plan, error) {
		return plan.Plan{}, errors.New("secret internal detail")
	}))
	slow := fakePlan("a.slow", func(ctx context.Context, _ Caller, _ map[string]any) (plan.Plan, error) {
		<-ctx.Done()
		return plan.Plan{}, ctx.Err()
	})
	slow.Limits.Timeout = 20 * time.Millisecond
	r.MustRegister(slow)
	ctx := context.Background()
	if _, err := r.Plan(ctx, viewer(), "a.conflict", nil); code(err) != CodeConflict {
		t.Errorf("conflict: %v", err)
	}
	_, err := r.Plan(ctx, viewer(), "a.boom", nil)
	if code(err) != CodeFailed || strings.Contains(err.Error(), "secret") {
		t.Errorf("an unexpected failure must not leak: %v", err)
	}
	if _, err := r.Plan(ctx, viewer(), "a.slow", nil); code(err) != CodeTimeout {
		t.Errorf("timeout: %v", err)
	}
}

func tokenCaller(id int64) Caller {
	c := viewer()
	c.Key, c.TokenID, c.TokenName = "token:"+string(rune('0'+id)), id, "assistant"
	return c
}

func TestGuard_RateDailyAndConcurrency(t *testing.T) {
	now := time.Date(2026, 10, 26, 22, 0, 0, 0, time.UTC)
	g := NewGuard(TokenLimits{PerMinute: 6, Burst: 3, PerDay: 5, Concurrent: 2})
	g.Now = func() time.Time { return now }

	// Burst of 3, then limited with a wait of 10 s (6 per minute).
	var rel []func()
	for i := 0; i < 2; i++ {
		f, err := g.Acquire("a")
		if err != nil {
			t.Fatal(err)
		}
		rel = append(rel, f)
	}
	// Two running: the third is refused by the concurrency cap, and costs nothing.
	if _, err := g.Acquire("a"); err == nil || err.Code != CodeRateLimited || err.RetryAfter <= 0 {
		t.Fatalf("concurrency: %v", err)
	}
	rel[0]()
	f, err := g.Acquire("a")
	if err != nil {
		t.Fatalf("after a release: %v", err)
	}
	f()
	rel[1]()
	if _, err := g.Acquire("a"); err == nil || err.RetryAfter != 10*time.Second {
		t.Fatalf("rate: %v", err)
	}
	// Another caller is unaffected.
	if f, err := g.Acquire("b"); err != nil {
		t.Fatal(err)
	} else {
		f()
	}
	// 10 s later one more call fits; the fifth call of the day is the last.
	now = now.Add(10 * time.Second)
	f, err = g.Acquire("a")
	if err != nil {
		t.Fatal(err)
	}
	f()
	now = now.Add(time.Minute)
	f, err = g.Acquire("a")
	if err != nil {
		t.Fatal(err)
	}
	f()
	now = now.Add(time.Minute)
	if _, err := g.Acquire("a"); err == nil || !strings.Contains(err.Message, "daily") || err.RetryAfter <= 0 {
		t.Fatalf("daily: %v", err)
	}
	// A new UTC day starts afresh.
	now = now.Add(3 * time.Hour)
	if f, err := g.Acquire("a"); err != nil {
		t.Fatalf("next day: %v", err)
	} else {
		f()
	}
}

func TestRegistry_LimitsAndLogOnlyForTokens(t *testing.T) {
	r := NewRegistry()
	r.Guard = NewGuard(TokenLimits{Burst: 2, PerMinute: 1})
	var log []CallRecord
	r.Log = func(c CallRecord) { log = append(log, c) }
	r.MustRegister(fake("disk.free", func(_ context.Context, _ Caller, _ In) (Out, error) {
		return Out{Data: map[string]any{"secretish": "viewing history"}}, nil
	}))
	ctx := context.Background()
	tok := tokenCaller(1)

	if _, err := r.Call(ctx, tok, "disk.free", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Call(ctx, tok, "disk.free", []byte(`{"q":"toolong"}`)); code(err) != CodeInvalid {
		t.Fatalf("want invalid, got %v", err)
	}
	_, err := r.Call(ctx, tok, "disk.free", nil)
	var ce *Error
	if !errors.As(err, &ce) || ce.Code != CodeRateLimited || ce.RetryAfter <= 0 {
		t.Fatalf("want rate_limited with RetryAfter, got %v", err)
	}
	if _, err := r.Call(ctx, tok, "no.such", nil); code(err) != CodeRateLimited {
		t.Fatalf("a refused call still counts against the limit, got %v", err)
	}

	// A person (no token) is neither limited nor logged.
	for i := 0; i < 5; i++ {
		if _, err := r.Call(ctx, viewer(), "disk.free", nil); err != nil {
			t.Fatal(err)
		}
	}
	got := []string{}
	for _, l := range log {
		got = append(got, l.Capability+":"+l.Result+":"+l.Code)
		if l.TokenID != 1 || l.TokenName != "assistant" || l.Kind != Read {
			t.Errorf("record: %+v", l)
		}
	}
	want := "disk.free:ok: disk.free:refused:invalid_input disk.free:limited:rate_limited no.such:limited:rate_limited"
	if strings.Join(got, " ") != want {
		t.Fatalf("log = %v", got)
	}
}

func TestSchemaJSON(t *testing.T) {
	s := &Schema{Type: Object, Required: []string{"q"}, Properties: map[string]*Schema{
		"q":    {Type: String, MaxLength: 5, Enum: []string{"a", "b"}},
		"n":    {Type: Integer, Min: Num(1), Max: Num(10)},
		"tags": {Type: Array, MaxItems: 3, Items: &Schema{Type: String, MaxLength: 4}},
	}}
	j := s.JSON()
	if j["type"] != "object" || j["additionalProperties"] != false {
		t.Fatalf("object: %v", j)
	}
	props := j["properties"].(map[string]any)
	n := props["n"].(map[string]any)
	if n["minimum"] != 1.0 || n["maximum"] != 10.0 || n["type"] != "integer" {
		t.Errorf("n: %v", n)
	}
	if props["q"].(map[string]any)["maxLength"] != 5 || props["tags"].(map[string]any)["maxItems"] != 3 {
		t.Errorf("bounds lost: %v", props)
	}
}
