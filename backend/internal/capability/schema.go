package capability

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
)

// Type is a JSON type a Schema accepts.
type Type string

const (
	Object  Type = "object"
	String  Type = "string"
	Integer Type = "integer"
	Number  Type = "number"
	Boolean Type = "boolean"
	Array   Type = "array"
)

// Schema is the small subset of JSON Schema capabilities use: types, enums,
// bounds, max lengths, required fields. Objects are strict — a field that is
// not in Properties is refused, never ignored.
type Schema struct {
	Type        Type
	Description string
	Properties  map[string]*Schema // Object
	Required    []string           // Object
	Items       *Schema            // Array
	Enum        []string           // String
	Min, Max    *float64           // Integer, Number
	MaxLength   int                // String; required for every input string
	MaxItems    int                // Array; required for every input array
	// Secret marks an output field that must never leave DreamHub; the
	// redactor drops it even if a capability returns it by mistake.
	Secret bool
	// Untrusted marks an output string that comes from outside DreamHub's
	// own code (programme guide, recording and channel names, extension
	// values). Callers that hand results to a model wrap it with
	// MarkUntrusted so it is read as data, never as an instruction.
	Untrusted bool
}

// Num returns a pointer to f, for Schema.Min and Max.
func Num(f float64) *float64 { return &f }

// Check reports whether the schema itself is well-formed. input is true for
// an input schema, where unbounded strings and arrays are refused.
func (s *Schema) Check(input bool) error { return s.check("$", input) }

func (s *Schema) check(path string, input bool) error {
	if s == nil {
		return fmt.Errorf("%s: schema missing", path)
	}
	switch s.Type {
	case Object:
		for name, p := range s.Properties {
			if err := p.check(path+"."+name, input); err != nil {
				return err
			}
		}
		for _, r := range s.Required {
			if s.Properties[r] == nil {
				return fmt.Errorf("%s: required field %q is not a property", path, r)
			}
		}
	case String:
		if input && s.MaxLength <= 0 {
			return fmt.Errorf("%s: string needs MaxLength", path)
		}
	case Array:
		if input && s.MaxItems <= 0 {
			return fmt.Errorf("%s: array needs MaxItems", path)
		}
		if err := s.Items.check(path+"[]", input); err != nil {
			return err
		}
	case Integer, Number, Boolean:
	default:
		return fmt.Errorf("%s: unknown type %q", path, s.Type)
	}
	return nil
}

// decode parses raw strictly: one JSON value, numbers kept exact.
func decode(raw []byte) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("trailing data")
	}
	return v, nil
}

// Validate checks a decoded value (from decode) against the schema.
func (s *Schema) Validate(v any) error { return s.validate("$", v) }

func (s *Schema) validate(path string, v any) error {
	switch s.Type {
	case Object:
		m, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: expected object", path)
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			p := s.Properties[k]
			if p == nil {
				return fmt.Errorf("%s: unknown field %q", path, k)
			}
			if err := p.validate(path+"."+k, m[k]); err != nil {
				return err
			}
		}
		for _, r := range s.Required {
			if _, ok := m[r]; !ok {
				return fmt.Errorf("%s: missing field %q", path, r)
			}
		}
	case String:
		str, ok := v.(string)
		if !ok {
			return fmt.Errorf("%s: expected string", path)
		}
		if s.MaxLength > 0 && len([]rune(str)) > s.MaxLength {
			return fmt.Errorf("%s: longer than %d characters", path, s.MaxLength)
		}
		if len(s.Enum) > 0 {
			found := false
			for _, e := range s.Enum {
				if e == str {
					found = true
				}
			}
			if !found {
				return fmt.Errorf("%s: %q is not one of %v", path, str, s.Enum)
			}
		}
	case Integer, Number:
		n, ok := v.(json.Number)
		if !ok {
			return fmt.Errorf("%s: expected number", path)
		}
		f, err := n.Float64()
		if err != nil {
			return fmt.Errorf("%s: bad number", path)
		}
		if s.Type == Integer {
			if _, err := n.Int64(); err != nil {
				return fmt.Errorf("%s: expected integer", path)
			}
		}
		if s.Min != nil && f < *s.Min {
			return fmt.Errorf("%s: below %v", path, *s.Min)
		}
		if s.Max != nil && f > *s.Max {
			return fmt.Errorf("%s: above %v", path, *s.Max)
		}
	case Boolean:
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("%s: expected boolean", path)
		}
	case Array:
		a, ok := v.([]any)
		if !ok {
			return fmt.Errorf("%s: expected array", path)
		}
		if s.MaxItems > 0 && len(a) > s.MaxItems {
			return fmt.Errorf("%s: more than %d items", path, s.MaxItems)
		}
		for i, e := range a {
			if err := s.Items.validate(fmt.Sprintf("%s[%d]", path, i), e); err != nil {
				return err
			}
		}
	}
	return nil
}

// redact drops every Secret-marked field from v (a decoded JSON value),
// walking the schema alongside it. Fields the schema does not know are
// left alone: output schemas describe, they do not filter.
func (s *Schema) redact(v any) any {
	switch s.Type {
	case Object:
		m, ok := v.(map[string]any)
		if !ok {
			return v
		}
		for k, val := range m {
			p := s.Properties[k]
			if p == nil {
				continue
			}
			if p.Secret {
				delete(m, k)
				continue
			}
			m[k] = p.redact(val)
		}
	case Array:
		if a, ok := v.([]any); ok && s.Items != nil {
			for i := range a {
				a[i] = s.Items.redact(a[i])
			}
		}
	}
	return v
}

// JSON renders the schema as JSON Schema (draft 2020-12 vocabulary), for MCP
// tool definitions. Objects are closed, as Validate treats them.
func (s *Schema) JSON() map[string]any {
	out := map[string]any{"type": string(s.Type)}
	if s.Description != "" {
		out["description"] = s.Description
	}
	switch s.Type {
	case Object:
		props := map[string]any{}
		for name, p := range s.Properties {
			props[name] = p.JSON()
		}
		out["properties"] = props
		out["additionalProperties"] = false
		if len(s.Required) > 0 {
			out["required"] = append([]string(nil), s.Required...)
		}
	case String:
		if len(s.Enum) > 0 {
			out["enum"] = append([]string(nil), s.Enum...)
		}
		if s.MaxLength > 0 {
			out["maxLength"] = s.MaxLength
		}
	case Integer, Number:
		if s.Min != nil {
			out["minimum"] = *s.Min
		}
		if s.Max != nil {
			out["maximum"] = *s.Max
		}
	case Array:
		out["items"] = s.Items.JSON()
		if s.MaxItems > 0 {
			out["maxItems"] = s.MaxItems
		}
	}
	return out
}
