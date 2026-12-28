package hubs

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"runtime"
	"strings"
	"testing"
	"time"
)

// R2-05: a path or continuation over the limits is refused before any work and without allocating its prefixes.
func TestTVFoldersOversizedPathIsRefusedBeforeAnyWork(t *testing.T) {
	f := newFolderFixture(t)
	loc := tvFolderRootID(fixRoot)
	f.fb.reads = map[string]int{}
	long := strings.Repeat("x/", 3000) + "x"
	deep := strings.Repeat("x/", 200) + "x"
	for name, q := range map[string]string{
		"long":  url.Values{"loc": {loc}, "path": {long}}.Encode(),
		"deep":  url.Values{"loc": {loc}, "path": {deep}}.Encode(),
		"after": url.Values{"loc": {loc}, "after": {strings.Repeat("A", 20000)}}.Encode(),
	} {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		t0 := time.Now()
		code, _, body := f.call(t, q)
		t.Logf("%s took %v", name, time.Since(t0))
		runtime.ReadMemStats(&after)
		if code != 400 {
			t.Errorf("%s: %d %.80s, want 400", name, code, body)
		}
		if grown := after.TotalAlloc - before.TotalAlloc; grown > 8<<20 {
			t.Errorf("%s: %d MiB allocated for a refused request", name, grown>>20)
		}
	}
	// an offline location is bounded the same way
	f.fb.offline[fixRoot] = true
	if code, _, _ := f.call(t, url.Values{"loc": {loc}, "path": {long}}.Encode()); code != 400 {
		t.Errorf("an offline location with a long path: %d, want 400", code)
	}
	if n := f.fb.reads[fixRoot]; n != 0 {
		t.Errorf("%d directory reads for refused requests", n)
	}
}

// The limits are exact: one over is refused, the limit itself is not refused for being over it. The continuation length
// is tested with a valid bound cursor padded with JSON whitespace (an invalid one would be refused by decoding anyway),
// a long single segment separately from depth.
func TestTVFoldersLimitsAreExact(t *testing.T) {
	f := newFolderFixture(t)
	loc := tvFolderRootID(fixRoot)
	_, p, _ := f.call(t, url.Values{"loc": {loc}, "n": {"1"}}.Encode())
	if p.Next == "" {
		t.Fatal("no continuation to pad")
	}
	raw, _ := base64.RawURLEncoding.DecodeString(p.Next)
	if !json.Valid(raw) {
		t.Fatal("cursor is not JSON")
	}
	pad := func(total int) string { // base64 of the JSON plus spaces, exactly total characters
		for n := 0; ; n++ {
			s := base64.RawURLEncoding.EncodeToString(append(append([]byte{}, raw...), []byte(strings.Repeat(" ", n))...))
			if len(s) >= total {
				return s
			}
		}
	}
	over := pad(tvFolderCursorMax + 1)
	if len(over) <= tvFolderCursorMax {
		t.Fatal("padding too short")
	}
	if code, _, _ := f.call(t, url.Values{"loc": {loc}, "after": {over}}.Encode()); code != 400 {
		t.Errorf("a padded valid continuation of %d characters: %d, want 400", len(over), code)
	}
	if code, _, _ := f.call(t, url.Values{"loc": {loc}, "after": {pad(tvFolderCursorMax - 8)}}.Encode()); code != 200 {
		t.Errorf("a padded valid continuation under the limit: %d, want 200", code)
	}
	one := strings.Repeat("s", tvFolderPathMax+1) // one long segment, depth 1
	if code, _, _ := f.call(t, url.Values{"loc": {loc}, "path": {one}}.Encode()); code != 400 {
		t.Errorf("a single segment of %d bytes: %d, want 400", len(one), code)
	}
	if code, _, _ := f.call(t, url.Values{"loc": {loc}, "path": {one[:tvFolderPathMax]}}.Encode()); code == 400 {
		t.Errorf("a single segment of exactly %d bytes is refused as too long", tvFolderPathMax)
	}
	if code, _, _ := f.call(t, url.Values{"loc": {loc}, "path": {strings.TrimSuffix(strings.Repeat("x/", 33), "/")}}.Encode()); code != 400 {
		t.Errorf("33 levels: %d, want 400", code)
	}
	if code, _, body := f.call(t, url.Values{"loc": {loc}, "path": {strings.TrimSuffix(strings.Repeat("x/", 32), "/")}}.Encode()); code == 400 && strings.Contains(body, "too long or too deep") {
		t.Errorf("32 levels is refused as too deep")
	}
}
