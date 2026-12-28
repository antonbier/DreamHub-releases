package extdecl

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Step is one segment of a Path: a key or an array index.
type pathStep struct {
	Key   string
	Index int
	IsIdx bool
}

// Path is a parsed "$.a.b[0]" expression. The syntax is deliberately tiny:
// keys and non-negative indexes, no wildcards, filters or expressions.
type Path []pathStep

// ParsePath parses "$", "$.a.b" and "$.a[0].b". Keys are letters, digits,
// '_' and '-', starting with a letter or '_'; indexes are 0-999; at most
// MaxPathDepth segments.
func ParsePath(s string) (Path, error) {
	if !strings.HasPrefix(s, "$") {
		return nil, errors.New("a path starts with $ (for example $.power.watts or $.items[0])")
	}
	rest := s[1:]
	var p Path
	for rest != "" {
		switch rest[0] {
		case '.':
			rest = rest[1:]
			i := strings.IndexAny(rest, ".[")
			if i < 0 {
				i = len(rest)
			}
			key := rest[:i]
			if !pathSeg.MatchString(key) {
				return nil, fmt.Errorf("%q is not a valid key (letters, digits, '_' and '-')", key)
			}
			p = append(p, pathStep{Key: key})
			rest = rest[i:]
		case '[':
			j := strings.IndexByte(rest, ']')
			if j < 0 {
				return nil, errors.New("missing ]")
			}
			n, err := strconv.Atoi(rest[1:j])
			if err != nil || n < 0 || n > 999 || rest[1:j] != strconv.Itoa(n) {
				return nil, fmt.Errorf("%q is not an index from 0 to 999", rest[1:j])
			}
			p = append(p, pathStep{Index: n, IsIdx: true})
			rest = rest[j+1:]
		default:
			return nil, fmt.Errorf("unexpected %q in the path", string(rest[0]))
		}
		if len(p) > MaxPathDepth {
			return nil, fmt.Errorf("at most %d levels deep", MaxPathDepth)
		}
	}
	return p, nil
}

// Eval follows the path in a decoded JSON document (decoded with
// UseNumber, or not). It returns the scalar found (string, bool, json.Number
// or float64); an object, array, null or a missing step is not found.
func (p Path) Eval(doc any) (any, bool) {
	cur, ok := p.walk(doc)
	if !ok {
		return nil, false
	}
	switch cur.(type) {
	case string, bool, json.Number, float64:
		return cur, true
	}
	return nil, false
}

// walk follows the path and returns whatever it ends on (also an array or an
// object), for the list source's array.
func (p Path) walk(doc any) (any, bool) {
	cur := doc
	for _, st := range p {
		if st.IsIdx {
			l, ok := cur.([]any)
			if !ok || st.Index >= len(l) {
				return nil, false
			}
			cur = l[st.Index]
			continue
		}
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[st.Key]; !ok {
			return nil, false
		}
	}
	return cur, true
}
