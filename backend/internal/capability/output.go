package capability

import "encoding/json"

// normalize round-trips a result through JSON so that redaction and size
// accounting see exactly what a caller would receive.
func normalize(r Result) (Result, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return Result{}, err
	}
	var out Result
	if err := json.Unmarshal(b, &out); err != nil {
		return Result{}, err
	}
	return out, nil
}

// redactResult applies the output schema to Data; Rows are described by
// the schema's "rows" property when present, else by Data's own shape.
// The output schema is an object with optional "data" and "rows" properties.
func redactResult(s *Schema, r Result) Result {
	if p := s.Properties["data"]; p != nil && r.Data != nil {
		r.Data = p.redact(r.Data)
	}
	if p := s.Properties["rows"]; p != nil && p.Items != nil {
		for i := range r.Rows {
			r.Rows[i] = p.Items.redact(r.Rows[i])
		}
	}
	return r
}

func size(r Result) int {
	b, _ := json.Marshal(r)
	return len(b)
}

// MarkUntrusted returns r with every string the output schema marks
// Untrusted replaced by {"untrusted": "<text>"}. r must come from Call (a
// normalised copy); the registry's own results are not modified in place
// beyond that copy.
func MarkUntrusted(s *Schema, r Result) Result {
	if s == nil {
		return r
	}
	if p := s.Properties["data"]; p != nil && r.Data != nil {
		r.Data = p.mark(r.Data)
	}
	if p := s.Properties["rows"]; p != nil && p.Items != nil {
		rows := make([]any, len(r.Rows))
		for i := range r.Rows {
			rows[i] = p.Items.mark(r.Rows[i])
		}
		r.Rows = rows
	}
	return r
}

func (s *Schema) mark(v any) any {
	switch s.Type {
	case String:
		if str, ok := v.(string); ok && s.Untrusted && str != "" {
			return map[string]any{"untrusted": str}
		}
	case Object:
		if m, ok := v.(map[string]any); ok {
			out := make(map[string]any, len(m))
			for k, val := range m {
				if p := s.Properties[k]; p != nil {
					val = p.mark(val)
				}
				out[k] = val
			}
			return out
		}
	case Array:
		if a, ok := v.([]any); ok && s.Items != nil {
			out := make([]any, len(a))
			for i := range a {
				out[i] = s.Items.mark(a[i])
			}
			return out
		}
	}
	return v
}
