package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/profile"
	"github.com/antonbier/DreamHub/backend/internal/rules"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// registerRuleRoutes mounts AutomationHub's routes (docs/assistant/RULES_PLAN.md).
// All need automation.manage (corePerms); a rule is only visible to its owner,
// and assistant tokens stay out of all of them (identity.go): a rule is
// written through a proposal, never directly.
func registerRuleRoutes(mux httpx.Mux, d Deps) {
	mux.HandleFunc("GET /api/v1/rules/catalog", handleRuleCatalog(d))
	mux.HandleFunc("GET /api/v1/rules", handleListRules(d))
	mux.HandleFunc("POST /api/v1/rules", handleCreateRule(d))
	mux.HandleFunc("POST /api/v1/rules/dry-run", handleDryRunDraft(d))
	mux.HandleFunc("GET /api/v1/rules/{id}", handleGetRule(d))
	mux.HandleFunc("PUT /api/v1/rules/{id}", handleUpdateRule(d))
	mux.HandleFunc("DELETE /api/v1/rules/{id}", handleDeleteRule(d))
	mux.HandleFunc("POST /api/v1/rules/{id}/stage", handleRuleStage(d))
	mux.HandleFunc("GET /api/v1/rules/{id}/envelope", handleRuleEnvelope(d))
	mux.HandleFunc("POST /api/v1/rules/{id}/confirm-run", handleRuleConfirmRun(d))
	mux.HandleFunc("POST /api/v1/rules/{id}/enabled", handleRuleEnabled(d))
	mux.HandleFunc("POST /api/v1/rules/{id}/dry-run", handleDryRunSaved(d))
	mux.HandleFunc("GET /api/v1/rules/{id}/runs", handleRuleRuns(d))
}

// ruleView is a stored rule as the API shows it.
type ruleView struct {
	ID           int64      `json:"id"`
	Rule         rules.Rule `json:"rule"`
	Enabled      bool       `json:"enabled"`
	PausedReason string     `json:"pausedReason,omitempty"`
	Failures     int        `json:"failures"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	// RunsToday and LastRun are set on the list and on a single rule.
	RunsToday int      `json:"runsToday"`
	LastRun   *runView `json:"lastRun,omitempty"`
}

type runView struct {
	ID      int64     `json:"id"`
	At      time.Time `json:"at"`
	Result  string    `json:"result"`
	Detail  string    `json:"detail,omitempty"`
	Changes int       `json:"changes"`
}

func toRunView(r store.RuleRun) runView {
	return runView{ID: r.ID, At: r.At, Result: r.Result, Detail: r.Detail, Changes: r.Changes}
}

func ruleID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_id", "id must be a number")
		return 0, false
	}
	return id, true
}

func writeRuleError(d Deps, w http.ResponseWriter, r *http.Request, err error) {
	var ve *rules.ValidationError
	var locked *profile.LockedError
	switch {
	case errors.As(err, &ve):
		httpx.WriteErrorDetails(w, r, http.StatusUnprocessableEntity, "invalid_rule", "the rule is not valid", map[string]any{"issues": ve.Issues})
	case errors.Is(err, rules.ErrForbidden):
		httpx.WriteError(w, r, http.StatusForbidden, "forbidden", "this profile may not manage automations")
	case errors.Is(err, store.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "rule_not_found", "no such rule")
	case errors.Is(err, rules.ErrStageRun):
		httpx.WriteError(w, r, http.StatusUnprocessableEntity, "stage_run_unavailable", "the run stage is raised only by confirming its envelope (POST /rules/{id}/confirm-run)")
	case errors.Is(err, rules.ErrEnvelopeChanged):
		httpx.WriteError(w, r, http.StatusConflict, "envelope_changed", "the rule or what it may use changed since the confirmation was shown; look at it again")
	case errors.Is(err, profile.ErrPinRequired):
		httpx.WriteError(w, r, http.StatusForbidden, "pin_required", "the PIN is needed to let a rule run on its own")
	case errors.Is(err, profile.ErrWrongPin):
		httpx.WriteError(w, r, http.StatusForbidden, "pin_wrong", "wrong PIN")
	case errors.As(err, &locked):
		w.Header().Set("Retry-After", strconv.Itoa(int(locked.RetryAfter.Seconds())+1))
		httpx.WriteError(w, r, http.StatusTooManyRequests, "pin_locked", "too many wrong PINs; try again later")
	case errors.Is(err, rules.ErrDuplicate):
		httpx.WriteError(w, r, http.StatusConflict, "rule_exists", "a rule with the same trigger and actions already exists")
	case errors.Is(err, rules.ErrLimit):
		httpx.WriteError(w, r, http.StatusConflict, "too_many_rules", "this profile has the maximum number of rules")
	default:
		d.Logger.Error("rule request failed", "requestId", httpx.RequestID(r.Context()), "error", err)
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not handle the rule")
	}
}

// readRule reads a rule document: the raw body, size-limited. Parse refuses
// everything outside the vocabulary.
func readRule(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, httpx.MaxBodyBytes+1))
	if err != nil || len(raw) > httpx.MaxBodyBytes {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "the rule is missing or too large")
		return nil, false
	}
	return raw, true
}

// view adds the run state to a stored rule.
func (d Deps) ruleView(ctx context.Context, u store.User, st rules.Stored) (ruleView, error) {
	v := ruleView{ID: st.ID, Rule: st.Rule, Enabled: st.Enabled, PausedReason: st.PausedReason, Failures: st.Failures,
		CreatedAt: st.CreatedAt, UpdatedAt: st.UpdatedAt}
	if v.Rule.Conditions == nil {
		v.Rule.Conditions = []rules.Condition{}
	}
	n, err := d.Store.CountRuleRunsSince(ctx, st.ID, d.midnight(ctx, u))
	if err != nil {
		return v, err
	}
	v.RunsToday = n
	runs, err := d.Store.RuleRuns(ctx, st.ID, 1)
	if err != nil {
		return v, err
	}
	if len(runs) > 0 {
		lr := toRunView(runs[0])
		v.LastRun = &lr
	}
	return v, nil
}

func (d Deps) zone(ctx context.Context, u store.User) *time.Location {
	if d.RuleZone != nil {
		if z := d.RuleZone(ctx, u); z != nil {
			return z
		}
	}
	return time.UTC
}

func (d Deps) midnight(ctx context.Context, u store.User) time.Time {
	z := d.zone(ctx, u)
	t := d.Now().In(z)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, z)
}

func handleListRules(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := current(r)
		list, err := d.Rules.List(r.Context(), u, perms(r))
		if err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		out := make([]ruleView, 0, len(list))
		for _, st := range list {
			v, err := d.ruleView(r.Context(), u, st)
			if err != nil {
				writeRuleError(d, w, r, err)
				return
			}
			out = append(out, v)
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"rules": out})
	}
}

func handleGetRule(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := ruleID(w, r)
		if !ok {
			return
		}
		u := current(r)
		st, err := d.Rules.Get(r.Context(), u, perms(r), id)
		if err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		v, err := d.ruleView(r.Context(), u, st)
		if err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"rule": v})
	}
}

// saved answers with the rule after a create/update/stage change.
func (d Deps) saved(w http.ResponseWriter, r *http.Request, status int, st rules.Stored) {
	v, err := d.ruleView(r.Context(), current(r), st)
	if err != nil {
		writeRuleError(d, w, r, err)
		return
	}
	httpx.WriteJSON(w, status, map[string]any{"rule": v})
}

func handleCreateRule(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, ok := readRule(w, r)
		if !ok {
			return
		}
		st, err := d.Rules.Create(r.Context(), current(r), perms(r), raw)
		if err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		d.saved(w, r, http.StatusCreated, st)
	}
}

func handleUpdateRule(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := ruleID(w, r)
		if !ok {
			return
		}
		raw, ok := readRule(w, r)
		if !ok {
			return
		}
		st, err := d.Rules.Update(r.Context(), current(r), perms(r), id, raw)
		if err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		d.saved(w, r, http.StatusOK, st)
	}
}

func handleDeleteRule(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := ruleID(w, r)
		if !ok {
			return
		}
		if err := d.Rules.Delete(r.Context(), current(r), perms(r), id); err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleRuleStage lowers or raises a rule between notify and propose.
func handleRuleStage(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := ruleID(w, r)
		if !ok {
			return
		}
		var body struct {
			Stage rules.Stage `json:"stage"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil || (body.Stage != rules.Notify && body.Stage != rules.Propose && body.Stage != rules.Run) {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"stage": "notify"|"propose"}`)
			return
		}
		st, err := d.Rules.SetStage(r.Context(), current(r), perms(r), id, body.Stage)
		if err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		d.saved(w, r, http.StatusOK, st)
	}
}

// handleRuleEnabled pauses or resumes a rule.
func handleRuleEnabled(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := ruleID(w, r)
		if !ok {
			return
		}
		var body struct {
			Enabled *bool `json:"enabled"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil || body.Enabled == nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"enabled": true|false}`)
			return
		}
		u := current(r)
		if err := d.Rules.SetEnabled(r.Context(), u, perms(r), id, *body.Enabled); err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		st, err := d.Rules.Get(r.Context(), u, perms(r), id)
		if err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		d.saved(w, r, http.StatusOK, st)
	}
}

func handleRuleRuns(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := ruleID(w, r)
		if !ok {
			return
		}
		// Get checks ownership.
		if _, err := d.Rules.Get(r.Context(), current(r), perms(r), id); err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		runs, err := d.Store.RuleRuns(r.Context(), id, rules.RunsKept)
		if err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		out := make([]runView, 0, len(runs))
		for _, run := range runs {
			out = append(out, toRunView(run))
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"runs": out})
	}
}

// computeDryRun replays the rule against recent history; nothing is applied
// or stored.
func (d Deps) computeDryRun(ctx context.Context, u store.User, p perm.Set, rule rules.Rule, id int64) (rules.DryRun, error) {
	in := rules.DryRunInput{Rule: rule, RuleID: id, Owner: u, Perms: p, Zone: d.zone(ctx, u)}
	if rule.Trigger.Event != "" {
		evs, err := rules.RecentEvents(ctx, d.Store, d.Capabilities, u.ID, rule.Trigger.Event, 20)
		if err != nil {
			return rules.DryRun{}, err
		}
		in.Events = evs
	}
	if id != 0 {
		n, err := d.Store.CountRuleRunsSince(ctx, id, d.midnight(ctx, u))
		if err != nil {
			return rules.DryRun{}, err
		}
		in.RunsToday = n
	}
	return d.RuleEval.Run(ctx, in), nil
}

func (d Deps) dryRun(w http.ResponseWriter, r *http.Request, rule rules.Rule, id int64) {
	out, err := d.computeDryRun(r.Context(), current(r), perms(r), rule, id)
	if err != nil {
		writeRuleError(d, w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func handleDryRunSaved(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := ruleID(w, r)
		if !ok {
			return
		}
		st, err := d.Rules.Get(r.Context(), current(r), perms(r), id)
		if err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		d.dryRun(w, r, st.Rule, id)
	}
}

// handleDryRunDraft validates a rule that is not saved yet and dry-runs it:
// the form's preview. Validation problems come back as invalid_rule.
func handleDryRunDraft(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, ok := readRule(w, r)
		if !ok {
			return
		}
		rule, err := rules.Parse(raw, d.Capabilities, perms(r))
		if err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		d.dryRun(w, r, rule, 0)
	}
}

// ruleCapability is a catalog entry a rule may use, with its schemas: the
// form is generated from this, so a new capability needs no frontend change.
type ruleCapability struct {
	ID          string         `json:"id"`
	Kind        string         `json:"kind"`
	Hub         string         `json:"hub"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Input       map[string]any `json:"input,omitempty"`
	Output      map[string]any `json:"output,omitempty"`
}

// handleRuleCatalog lists the capabilities this profile can put in a rule:
// not the sensitive ones and not those it lacks the permission for (Parse
// refuses both, so offering them would only lead to an error).
func handleRuleCatalog(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out := []ruleCapability{}
		p := perms(r)
		for _, e := range d.Capabilities.List() {
			if e.Sensitive || !p.Has(e.Perm) {
				continue
			}
			c := ruleCapability{ID: e.ID, Kind: string(e.Kind), Hub: e.Hub, Title: e.Title, Description: e.Description}
			if e.Input != nil {
				c.Input = e.Input.JSON()
			}
			if e.Output != nil {
				c.Output = e.Output.JSON()
			}
			out = append(out, c)
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"capabilities": out})
	}
}

// handleRuleEnvelope shows what a person would confirm for the run stage:
// the rule as it would run, the capabilities it may use, the caps, and why it
// cannot run on its own if it cannot. It changes nothing.
func handleRuleEnvelope(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := ruleID(w, r)
		if !ok {
			return
		}
		v, err := d.Rules.Envelope(r.Context(), current(r), perms(r), id)
		if err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		issues := v.Issues
		if issues == nil {
			issues = []rules.Issue{}
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"envelope": v.Envelope, "hash": v.Hash, "issues": issues, "confirmed": v.Confirmed,
			"runEnabled": d.runEnabled(r.Context(), current(r)),
			"caps": map[string]any{
				"perHour": rules.RunPerHour, "minIntervalSeconds": int(rules.RunMinInterval / time.Second),
				"extensionPerHour": rules.ExtPerHour, "extensionPerDay": rules.ExtPerDay,
				"maxPerDay": rules.RunMaxPerDay, "maxChanges": rules.RunMaxChanges,
			},
		})
	}
}

// handleRuleConfirmRun is the only way a rule reaches the run stage. It is a
// person's step: a token of any kind is refused (assistant tokens never get
// this far; an app's api token is refused here), the profile's PIN is asked
// whenever it has one, and the body names the envelope hash the person was
// shown, so what is confirmed is exactly what was on the screen.
func handleRuleConfirmRun(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if httpx.TokenKind(r.Context()) != "" {
			httpx.WriteError(w, r, http.StatusForbidden, codeTokenCannotConfirm, "only a person, signed in to a profile, can let a rule run on its own")
			return
		}
		id, ok := ruleID(w, r)
		if !ok {
			return
		}
		var body struct {
			Hash string `json:"hash"`
			Pin  string `json:"pin"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil || body.Hash == "" {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"hash": "...", "pin": "..." (when the profile has a PIN)}`)
			return
		}
		u := current(r)
		if d.Profiles != nil {
			if err := d.Profiles.CheckPin(u, body.Pin); err != nil {
				writeRuleError(d, w, r, err)
				return
			}
		}
		st, err := d.Rules.ConfirmRun(r.Context(), u, perms(r), id, body.Hash)
		if err != nil {
			writeRuleError(d, w, r, err)
			return
		}
		// The change log says who let which rule run on its own and under
		// which envelope.
		detail, _ := json.Marshal(map[string]any{"source": "person", "rule": st.ID, "envelope": st.Envelope})
		_ = d.Store.AppendChange(r.Context(), store.ChangeEntry{UserID: u.ID, Action: "rule.confirmRun", Detail: detail,
			Summary: fmt.Sprintf("Let automation %q (rule #%d) run on its own", rules.Clean(st.Rule.Name, rules.MaxNameRunes), st.ID)})
		d.saved(w, r, http.StatusOK, st)
	}
}

// runEnabled reads the global kill switch for the confirmation view.
func (d Deps) runEnabled(ctx context.Context, u store.User) bool {
	v, err := d.Settings.Values(ctx, u)
	return err == nil && v.Bool(settings.KeyAutomationRunEnabled)
}
