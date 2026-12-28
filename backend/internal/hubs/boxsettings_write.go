package hubs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/boxsettings"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/profile"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Changing the receiver's settings (docs/BOXSETTINGS_PLAN.md, S3). Every
// change is a plan; confirming it sets the values one by one from inside
// enigma2, reads each back and, if the box does not hold what was sent, puts
// the earlier ones back. A risky setting needs the profile's PIN (or, for a
// profile without one, an explicit "are you sure") before a plan exists.

// Error codes of the write routes.
const (
	CodeSettingsReadOnly    = "boxsettings_read_only"        // this box cannot be changed from here
	CodeSettingsNoSuch      = "boxsettings_no_such_setting"  // not in the box's list, or not changeable
	CodeSettingsNothing     = "boxsettings_nothing_changed"  // every value is what the box has
	CodeSettingsMismatch    = "boxsettings_write_mismatch"   // the box does not hold what was set
	CodeSettingsRiskConfirm = "boxsettings_risk_unconfirmed" // a risky setting without PIN or confirmation
)

// maxSettingChanges caps one plan.
const maxSettingChanges = 40

type settingChangeRequest struct {
	Section string `json:"section"`
	Path    string `json:"path"`
	Value   any    `json:"value"`
}

type settingsPlanRequest struct {
	Changes []settingChangeRequest `json:"changes"`
	// Pin is the profile's PIN, needed when a change is risky and the profile
	// has one; ConfirmRisk is the "are you sure" for a profile without a PIN.
	Pin         string `json:"pin"`
	ConfirmRisk bool   `json:"confirmRisk"`
}

// SettingChange is a line of the preview. Value is what the box takes;
// ValueLabel is the box's text for a choice.
type SettingChange struct {
	Section      string `json:"section"`
	Path         string `json:"path"`
	Label        string `json:"label"`
	Value        any    `json:"value"`
	ValueLabel   string `json:"valueLabel,omitempty"`
	Risk         string `json:"risk,omitempty"`
	RiskCategory string `json:"riskCategory,omitempty"`
	GuiRestart   bool   `json:"guiRestart,omitempty"`
}

// Problem codes of the preview's warnings.
const (
	ProblemSettingsGuiRestart = "boxsettings.guiRestart" // params: labels
	ProblemSettingsNotSaved   = "boxsettings.notSaved"   // the box saves its settings at the next clean shutdown
	ProblemSettingsRisk       = "boxsettings.risk"       // params: labels, categories
)

type plannedSetting struct {
	section string
	item    boxsettings.Item
	before  any
	after   any
}

func (h *BoxSettings) planWrite(w http.ResponseWriter, r *http.Request) {
	var req settingsPlanRequest
	if err := httpx.DecodeJSON(r, &req); err != nil || len(req.Changes) == 0 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"changes": [{"section", "path", "value"}], "pin", "confirmRisk"}`)
		return
	}
	if len(req.Changes) > maxSettingChanges {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "too many changes in one plan")
		return
	}
	ctx := r.Context()
	user, _ := httpx.User(ctx)
	writer, ok := h.WC.(webcontrol.BoxSettingsWriter)
	if !ok || !writer.CanWriteSettings(ctx) || h.Plans == nil {
		httpx.WriteError(w, r, http.StatusConflict, CodeSettingsReadOnly, "this box's settings cannot be changed from here")
		return
	}
	// The list as the box has it now — not a cached one: the preview's
	// "before" must be true.
	cat, err := h.catalog(ctx, true)
	if err != nil {
		if errors.Is(err, errBoxSettingsUnsupported) || errors.Is(err, errBoxSettingsNeedsPlugin) {
			httpx.WriteError(w, r, http.StatusConflict, CodeSettingsReadOnly, "this box's settings cannot be changed from here")
			return
		}
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach the box")
		return
	}

	var planned []plannedSetting
	seen := map[string]bool{}
	for _, c := range req.Changes {
		_, items, found := cat.Section(c.Section)
		if !found || seen[c.Path] {
			httpx.WriteError(w, r, http.StatusNotFound, CodeSettingsNoSuch, "no such setting")
			return
		}
		seen[c.Path] = true
		var item *boxsettings.Item
		for i := range items {
			if items[i].Path == c.Path {
				item = &items[i]
			}
		}
		if item == nil || !changeable(*item) {
			httpx.WriteError(w, r, http.StatusNotFound, CodeSettingsNoSuch, "no such setting, or one that cannot be changed")
			return
		}
		value, ok := normalizeSetting(*item, c.Value)
		if !ok {
			httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was planned", map[string]httpx.FieldError{c.Path: {Code: "invalid"}})
			return
		}
		if sameSetting(*item, item.Value, value) {
			continue // already what the box has
		}
		planned = append(planned, plannedSetting{section: c.Section, item: *item, before: item.Value, after: value})
	}
	if len(planned) == 0 {
		httpx.WriteError(w, r, http.StatusConflict, CodeSettingsNothing, "the box already has these values")
		return
	}

	// The extra step for a setting that can make the box unusable.
	var risky []plannedSetting
	for _, p := range planned {
		if p.item.Risk != boxsettings.RiskNone {
			risky = append(risky, p)
		}
	}
	if len(risky) > 0 {
		if user.HasPin() {
			var err error
			if h.CheckPin != nil {
				err = h.CheckPin(user, req.Pin)
			} else {
				err = profile.ErrWrongPin
			}
			var locked *profile.LockedError
			switch {
			case errors.As(err, &locked):
				w.Header().Set("Retry-After", strconv.Itoa(int(locked.RetryAfter.Seconds())+1))
				httpx.WriteError(w, r, http.StatusTooManyRequests, "pin_locked", "too many wrong PINs; wait and try again")
				return
			case errors.Is(err, profile.ErrPinRequired):
				httpx.WriteError(w, r, http.StatusForbidden, "pin_required", "the PIN is needed for this change")
				return
			case err != nil:
				httpx.WriteError(w, r, http.StatusForbidden, "pin_wrong", "wrong PIN")
				return
			}
		} else if !req.ConfirmRisk {
			httpx.WriteError(w, r, http.StatusForbidden, CodeSettingsRiskConfirm, "this change can make the box unusable; confirm it first")
			return
		}
	}

	var lines []plan.Change
	var restart, riskLabels, riskCats []string
	for _, p := range planned {
		lines = append(lines, plan.Change{
			Type:   "boxsettings.set",
			Before: settingLine(p, p.before),
			After:  settingLine(p, p.after),
		})
		if p.item.GuiRestart {
			restart = append(restart, p.item.Label)
		}
		if p.item.Risk != boxsettings.RiskNone {
			riskLabels = append(riskLabels, p.item.Label)
			riskCats = append(riskCats, p.item.RiskCategory)
		}
	}
	var warnings []status.Problem
	if len(riskLabels) > 0 {
		warnings = append(warnings, status.Problem{Code: ProblemSettingsRisk, Params: map[string]any{"labels": riskLabels, "categories": riskCats}})
	}
	if len(restart) > 0 {
		warnings = append(warnings, status.Problem{Code: ProblemSettingsGuiRestart, Params: map[string]any{"labels": restart}})
	}
	warnings = append(warnings, status.Problem{Code: ProblemSettingsNotSaved})

	fingerprint := func(ctx context.Context) (string, error) { return h.settingsFingerprint(ctx, planned) }
	fp, err := fingerprint(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach the box")
		return
	}
	detail := make([]map[string]any, 0, len(planned))
	for _, p := range planned { // never a secret: those are refused above
		detail = append(detail, map[string]any{"section": p.section, "path": p.item.Path, "before": p.before, "after": p.after})
	}
	pl := h.Plans.Create(ctx, user, plan.Draft{
		Action:      "boxsettings.set",
		Changes:     lines,
		Warnings:    warnings,
		Summary:     fmt.Sprintf("Box settings: %d changed", len(planned)),
		Detail:      map[string]any{"settings": detail},
		Fingerprint: fp,
		Current:     fingerprint,
		Execute:     func(ctx context.Context) error { return h.applySettings(ctx, writer, planned) },
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": pl})
}

func settingLine(p plannedSetting, v any) SettingChange {
	line := SettingChange{
		Section: p.section, Path: p.item.Path, Label: p.item.Label, Value: v,
		Risk: string(p.item.Risk), RiskCategory: p.item.RiskCategory, GuiRestart: p.item.GuiRestart,
	}
	if p.item.Kind == webcontrol.KindChoice {
		cur := scalarText(v)
		for _, ch := range p.item.Choices {
			if ch.Value == cur {
				line.ValueLabel = ch.Label
			}
		}
	}
	return line
}

// changeable: a setting the plan may set — not a heading, a read-only kind, a
// secret (a PIN is changed on the TV) or something the box keeps for itself.
func changeable(it boxsettings.Item) bool {
	switch it.Kind {
	case webcontrol.KindChoice, webcontrol.KindBool, webcontrol.KindNumber, webcontrol.KindText, webcontrol.KindMultiChoice:
	default:
		return false
	}
	return !it.Secret && !it.State
}

func scalarText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

// normalizeSetting checks value against the item's kind and its choices, and
// returns it in the shape the box lists it in.
func normalizeSetting(it boxsettings.Item, v any) (any, bool) {
	known := func(s string) bool {
		if len(it.Choices) == 0 {
			return true
		}
		for _, ch := range it.Choices {
			if ch.Value == s {
				return true
			}
		}
		return false
	}
	switch it.Kind {
	case webcontrol.KindBool:
		b, ok := v.(bool)
		return b, ok
	case webcontrol.KindNumber:
		n, ok := v.(float64)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) || math.Abs(n) > 1<<40 {
			return nil, false
		}
		return n, true
	case webcontrol.KindChoice:
		var s string
		switch x := v.(type) {
		case string:
			s = x
		case float64:
			s = scalarText(x)
		default:
			return nil, false
		}
		return s, known(s)
	case webcontrol.KindText:
		s, ok := v.(string)
		if !ok || len(s) > 256 || strings.ContainsAny(s, "\x00\r\n") {
			return nil, false
		}
		return s, true
	case webcontrol.KindMultiChoice:
		list, ok := v.([]any)
		if !ok || len(list) > 64 {
			return nil, false
		}
		out := make([]any, 0, len(list))
		seen := map[string]bool{}
		for _, e := range list {
			n, ok := e.(float64)
			if !ok || seen[scalarText(n)] || !known(scalarText(n)) {
				return nil, false
			}
			seen[scalarText(n)] = true
			out = append(out, n)
		}
		return out, true
	}
	return nil, false
}

// sameSetting compares two values of one item; a multi-choice is a set.
func sameSetting(it boxsettings.Item, a, b any) bool {
	if it.Kind == webcontrol.KindMultiChoice {
		la, _ := a.([]any)
		lb, _ := b.([]any)
		if len(la) != len(lb) {
			return false
		}
		have := map[string]bool{}
		for _, e := range la {
			have[scalarText(e)] = true
		}
		for _, e := range lb {
			if !have[scalarText(e)] {
				return false
			}
		}
		return true
	}
	return scalarText(a) == scalarText(b)
}

// current reads the planned items from the box (not from the cache).
func (h *BoxSettings) current(ctx context.Context, planned []plannedSetting) (map[string]any, error) {
	reader, ok := h.WC.(webcontrol.BoxSettingsReader)
	if !ok {
		return nil, errBoxSettingsUnsupported
	}
	out := map[string]any{}
	read := map[string]bool{}
	for _, p := range planned {
		if read[p.section] {
			continue
		}
		read[p.section] = true
		items, err := reader.ConfigItems(ctx, p.section)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			out[it.Path] = it.Value
		}
	}
	return out, nil
}

// settingsFingerprint changes when any planned setting changed on the box
// since the preview.
func (h *BoxSettings) settingsFingerprint(ctx context.Context, planned []plannedSetting) (string, error) {
	cur, err := h.current(ctx, planned)
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	for _, p := range planned {
		b, _ := json.Marshal(cur[p.item.Path])
		fmt.Fprintf(sum, "%s=%s\n", p.item.Path, b)
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// applySettings sets the values one by one, reading each back. If one fails
// or the box does not hold it, the ones set before are put back.
func (h *BoxSettings) applySettings(ctx context.Context, writer webcontrol.BoxSettingsWriter, planned []plannedSetting) error {
	defer h.forget(ctx) // whatever happened, the list is read again next time
	var done []plannedSetting
	undo := func() {
		for i := len(done) - 1; i >= 0; i-- {
			_ = writer.SetConfig(ctx, done[i].section, done[i].item.Path, done[i].before)
		}
	}
	for _, p := range planned {
		if err := writer.SetConfig(ctx, p.section, p.item.Path, p.after); err != nil {
			undo()
			return err
		}
		done = append(done, p)
		cur, err := h.current(ctx, []plannedSetting{p})
		if err != nil || !sameSetting(p.item, cur[p.item.Path], p.after) {
			undo()
			return &plan.Failure{Status: http.StatusBadGateway, Code: CodeSettingsMismatch, Message: "the box does not hold what was set: " + p.item.Path, Err: err}
		}
	}
	return nil
}

// forget drops the cached read of the box, so the next view shows the change.
func (h *BoxSettings) forget(ctx context.Context) {
	h.mu.Lock()
	delete(h.cache, box.Key(ctx))
	h.mu.Unlock()
}
