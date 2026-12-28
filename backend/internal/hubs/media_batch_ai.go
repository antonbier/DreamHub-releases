package hubs

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/ai"
	"github.com/antonbier/DreamHub/backend/internal/naming"
	"github.com/antonbier/DreamHub/backend/internal/settings"
)

// AI for the unclear rows of a batch rename (docs/RENAME_PLAN.md, R4). Only
// the rows the rules and the databases left unclear are sent, in one call for
// the whole batch (counted against the daily AI budget like every AI task),
// and only when the person asks for it (batchRenameRequest.AI) — never on
// every preview. The answer is fields, not a name: the name is built by the
// naming scheme as always, and the row shows it with the "AI" badge and the
// reason; the name it had before stays offered as a candidate. A re-plan
// (choosing a name, changing the show) sends the answers back
// (batchRenameRequest.AIAnswers) instead of asking again.

// batchAIAnswer is the AI's answer for one row, as the preview carries it and
// sends it back.
type batchAIAnswer struct {
	Fields naming.Fields `json:"fields"`
	Reason string        `json:"reason"`
}

// aiPrepare takes the AI's answers into the rows: the ones sent back by the
// preview, and — when ask is set — new ones for the unclear rows that have no
// answer yet. It returns an error code (as aiGate's) when asking is not
// possible; the plan is then refused as a whole.
func (h *Media) aiPrepare(ctx context.Context, v settings.Values, ask bool, given map[string]batchAIAnswer, chosen map[string]string, items []batchItem) (string, error) {
	for i := range items {
		it := &items[i]
		if it.Status == BatchSkipped {
			continue
		}
		if a, ok := given[it.Path]; ok {
			h.aiApply(it, a)
		} else if a, ok := given[it.raw]; ok {
			h.aiApply(it, a)
		}
	}
	if !ask {
		return "", nil
	}
	if h.AI == nil {
		return "ai_not_configured", nil
	}
	var rows []*batchItem
	var inputs []ai.NameInput
	for i := range items {
		it := &items[i]
		if it.Status == BatchSkipped || it.ai != nil || it.Fields.Title == "" || len(rows) >= ai.MaxNameBatch {
			continue
		}
		if _, ok := chosen[it.Path]; ok {
			continue // the person named it
		}
		if _, ok := chosen[it.raw]; ok {
			continue
		}
		if confidenceOf(it.Fields, it.baseSource, it.Fields != it.base) != ConfidenceUnclear {
			continue
		}
		in := ai.NameInput{FileName: it.Before, Title: it.recTitle, Description: it.recDesc}
		if in.Title == "" {
			in.Title = it.Fields.Title
		}
		if d := h.extraFor(it.Path, nil).Date; !d.IsZero() {
			in.Aired = d.Format("2006-01-02")
		}
		if it.Show != nil {
			in.Candidates = append(in.Candidates, "show: "+it.Show.Name)
		}
		for _, c := range it.episodeCands {
			in.Candidates = append(in.Candidates, fmt.Sprintf("S%02dE%02d %s", c.ep.Season, c.ep.Number, c.ep.Name))
		}
		rows = append(rows, it)
		inputs = append(inputs, in)
	}
	if len(rows) == 0 {
		return "", nil
	}
	cfg, code := aiGate(ctx, h.Store, v, h.Now)
	if code != "" {
		return code, nil
	}
	answers, err := h.AI.SuggestNames(ctx, cfg, inputs)
	if err != nil {
		return "ai_unavailable", err
	}
	for _, a := range answers {
		if a.Index >= 0 && a.Index < len(rows) {
			h.aiApply(rows[a.Index], batchAIAnswer{Fields: a.Fields, Reason: a.Reason})
		}
	}
	return "", nil
}

// aiApply puts an answer's fields on the row, unless they are not usable or
// say nothing the row didn't have.
func (h *Media) aiApply(it *batchItem, a batchAIAnswer) {
	a.Reason = strings.TrimSpace(a.Reason)
	if !a.Fields.Valid() || a.Fields == it.Fields {
		return
	}
	if len([]rune(a.Reason)) > 200 {
		a.Reason = string([]rune(a.Reason)[:200])
	}
	it.preAI = it.Fields
	it.Fields = a.Fields
	it.ai = &a
	it.AI = &a
}

// aiOrigin is the source the row's name had before the AI changed it.
func aiOrigin(it *batchItem) string {
	switch {
	case it.preAI == it.base:
		return it.baseSource
	case it.fillSource != "":
		return it.fillSource
	}
	return SourceTMDB
}

// aiGateError is a plan the AI could not be asked for, as the route answers it.
func aiGateError(code string) error {
	if code == "ai_unavailable" {
		return newPlanError(http.StatusBadGateway, code, "could not get name suggestions from the AI")
	}
	return newPlanError(aiGateStatus(code), code, "the AI call can't be made right now")
}
