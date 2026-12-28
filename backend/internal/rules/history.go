package rules

import (
	"context"
	"encoding/json"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Journal is the persisted event feed (store.Store).
type Journal interface {
	Notifications(ctx context.Context, userID int64, limit int, unreadOnly bool) ([]store.Notification, error)
}

// journalWindow is how many of the latest feed entries RecentEvents looks
// through to find n of one kind.
const journalWindow = 500

// RecentEvents returns up to n recent occurrences of an Event capability,
// newest first, from the persisted feed. Parameters are cut down to what the
// capability's schema lists, without secret fields — the same as a live
// delivery. An event with no bus key (an extension's) has no history here.
func RecentEvents(ctx context.Context, j Journal, cat Catalog, userID int64, eventID string, n int) ([]capability.Occurrence, error) {
	e, ok := cat.Get(eventID)
	if !ok || e.Kind != capability.Event || e.Source == "" || n <= 0 {
		return nil, nil
	}
	rows, err := j.Notifications(ctx, userID, journalWindow, false)
	if err != nil {
		return nil, err
	}
	var out []capability.Occurrence
	for _, row := range rows {
		if row.Key != e.Source {
			continue
		}
		out = append(out, capability.Occurrence{ID: eventID, At: row.At, Params: pick(e.Output, row.Params)})
		if len(out) == n {
			break
		}
	}
	return out, nil
}

func pick(s *capability.Schema, raw json.RawMessage) map[string]any {
	out := map[string]any{}
	if s == nil || len(raw) == 0 {
		return out
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return out
	}
	for k, p := range s.Properties {
		if v, ok := m[k]; ok && !p.Secret {
			out[k] = v
		}
	}
	return out
}
