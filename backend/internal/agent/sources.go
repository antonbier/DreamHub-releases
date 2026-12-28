package agent

import (
	"encoding/json"
	"fmt"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/hub"
)

// sourceKinds maps the hub that owns a read capability to the kind of thing
// its rows are. Reads of other hubs (disk, status, settings) have no rows
// worth citing.
var sourceKinds = map[string]string{
	hub.IDMedia:  "recording",
	hub.IDTimer:  "timer",
	hub.IDGuide:  "programme",
	hub.IDSeries: "series",
}

// noteSources lists the rows a read returned as sources: what the answer may
// be built from. Only a label and a time are kept; the text is the box's, so
// the screen shows it as plain text.
func (r *run) noteSources(e capability.Entry, res capability.Result) {
	kind := sourceKinds[e.Hub]
	if kind == "" {
		return
	}
	rows := res.Rows
	if res.Data != nil && len(rows) == 0 {
		rows = []any{res.Data}
	}
	for _, row := range rows {
		m := asMap(row)
		title := firstString(m, "title", "name")
		if title == "" {
			continue
		}
		s := Source{
			Capability: e.ID, Kind: kind, Title: shorten(title, 200),
			Detail: shorten(firstString(m, "serviceName", "channel", "channelName", "folder"), 120),
			Time:   firstInt(m, "time", "begin", "start"),
		}
		key := fmt.Sprintf("%s|%s|%d", s.Kind, s.Title, s.Time)
		if r.sources[key] {
			continue
		}
		r.sources[key] = true
		if len(r.ans.Sources) >= r.lim.MaxSources {
			r.ans.MoreSources++
			continue
		}
		r.ans.Sources = append(r.ans.Sources, s)
	}
}

// asMap turns a row (any struct a capability returned) into a generic map.
func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func firstInt(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		switch n := m[k].(type) {
		case float64:
			return int64(n)
		case json.Number:
			if v, err := n.Int64(); err == nil {
				return v
			}
		case int64:
			return n
		}
	}
	return 0
}
