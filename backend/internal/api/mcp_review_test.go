package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/capability"
)

func walkStrings(path string, s *capability.Schema, visit func(path string, s *capability.Schema)) {
	if s == nil {
		return
	}
	switch s.Type {
	case capability.String:
		visit(path, s)
	case capability.Object:
		for k, p := range s.Properties {
			walkStrings(path+"."+k, p, visit)
		}
	case capability.Array:
		walkStrings(path+"[]", s.Items, visit)
	}
}

// Strings in tool results that DreamHub itself produces (fixed vocabulary,
// numbers formatted by its own code, setting keys). Everything else a tool can
// return must be flagged Untrusted. A new output string fails this test until
// someone decides which it is.
var ownOutputStrings = map[string]bool{
	"disk.free.rows[].capacityText":  true,
	"disk.free.rows[].freeText":      true,
	"hub.status.rows[].id":           true,
	"hub.status.rows[].status":       true,
	"library.requests.rows[].kind":   true, // film / series, set by DreamHub
	"library.requests.rows[].state":  true,
	"library.search.rows[].kind":     true,
	"settings.read.rows[].key":       true,
	"settings.read.rows[].section":   true,
	"settings.read.rows[].type":      true,
	"timers.conflicts.rows[].source": true, // "SerienRecorder" / "AutoTimer", set by DreamHub
	"timers.list.rows[].source":      true,
	"timers.next.data.source":        true,
}

func TestMCP_EveryOutputStringIsMarkedOrOwn(t *testing.T) {
	e := newEnv(t)
	seen := map[string]bool{}
	for _, c := range e.app.Capabilities.List() {
		if c.Kind == capability.Event {
			continue // events feed rules, they are not tool results
		}
		walkStrings(c.ID, c.Output, func(path string, s *capability.Schema) {
			if s.Untrusted || s.Secret || len(s.Enum) > 0 {
				return
			}
			seen[path] = true
			if !ownOutputStrings[path] {
				t.Errorf("%s is an output string that is neither flagged Untrusted nor on the DreamHub-own list", path)
			}
		})
	}
	for p := range ownOutputStrings {
		if !seen[p] {
			t.Errorf("%s is on the own list but is no longer an unflagged output string; remove it", p)
		}
	}
}

// rawTool is one tools/call over plain HTTP, safe to use from goroutines.
func rawTool(url, secret, name string) (status int, limited bool) {
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":{}}}`
	req, _ := http.NewRequest("POST", url+"/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+secret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.Contains(string(b), "rate_limited")
}

// Load on the mock with the small-box limits: a token that hammers the
// endpoint from many connections is held to its burst and the box keeps
// answering — with a clean 200/429, never a 5xx — and another token is not
// starved by it.
func TestMCP_LoadIsHeldToTheLimits(t *testing.T) {
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", `,"allowed":["timers.list","disk.free"]`)
	other, _ := newKindToken(t, e, "mcp", `,"allowed":["disk.free"]`)

	var mu sync.Mutex
	counts := map[int]int{}
	var limited, ok int
	var wg sync.WaitGroup
	for w := 0; w < 12; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				name := "timers_list"
				if i%3 == 0 {
					name = "proposals_list" // the token's own meta tool is limited too
				}
				st, lim := rawTool(e.srv.URL, secret, name)
				mu.Lock()
				counts[st]++
				if lim {
					limited++
				} else if st == 200 {
					ok++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	for st, n := range counts {
		if st != 200 && st != 429 {
			t.Errorf("%d answers with status %d", n, st)
		}
	}
	// 300 calls arrive within moments: the burst (10) plus a trickle of
	// refill may pass; everything else is refused.
	if ok > 20 {
		t.Errorf("%d calls passed; the burst is 10", ok)
	}
	if limited+counts[429] < 250 {
		t.Errorf("only %d refused of 300 (limited %d, 429 %d)", limited+counts[429], limited, counts[429])
	}
	// The other token has its own budget (the global concurrency cap may
	// answer 429 at the very moment; the budget itself must not be shared).
	var got int
	for i := 0; i < 5 && got == 0; i++ {
		if st, lim := rawTool(e.srv.URL, other, "disk_free"); st == 200 && !lim {
			got++
		}
	}
	if got == 0 {
		t.Error("a second token was starved by the first")
	}
	// The log has rows for the limited calls, and for the meta tool.
	calls, err := e.store.Calls(context.Background(), 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var meta, refused bool
	for _, c := range calls {
		meta = meta || c.Capability == "proposals_list"
		refused = refused || c.Result == "limited"
	}
	if !meta || !refused {
		t.Errorf("call log lacks the meta tool (%v) or limited calls (%v)", meta, refused)
	}
}

// The call log holds who called what and how it went — never the input or the
// answer, which can contain viewing history.
func TestMCP_CallLogHoldsNoContent(t *testing.T) {
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", `,"allowed":["recordings.search"]`)
	toolCall(t, e, secret, "recordings_search", `{"query":"NEEDLE-QUERY-7731"}`)
	toolCall(t, e, secret, "recordings_search", `{"query":"NEEDLE-QUERY-7731","bogus":1}`)
	calls, err := e.store.Calls(context.Background(), 0, 50)
	if err != nil || len(calls) == 0 {
		t.Fatalf("calls: %v %v", calls, err)
	}
	b, _ := json.Marshal(calls)
	if strings.Contains(string(b), "NEEDLE") {
		t.Errorf("the call log holds input: %s", b)
	}
}

// Errors tell the model what went wrong in plain words and nothing about the
// box: no paths, no SQL, no Go internals, no secrets.
func TestMCP_ErrorsLeakNothing(t *testing.T) {
	e := newEnv(t)
	enableMCP(t, e)
	secret, _ := newKindToken(t, e, "mcp", "")
	bad := []string{`{"x":1}`, `[]`, `"s"`, `{"query":{}}`, `{"limit":-5}`, `{"cursor":"zzz"}`, `{"cursor":"n:99999999999999999999"}`}
	var list struct{ Tools []struct{ Name string } }
	json.Unmarshal(mcpCall(t, e, secret, "tools/list", "").Result, &list)
	leaks := []string{"/home/", "/var/", ".go:", "goroutine", "sql", "SELECT", "dh_", "panic", "runtime."}
	for _, tl := range list.Tools {
		for _, args := range bad {
			r := mcpCall(t, e, secret, "tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, tl.Name, args))
			text := string(r.Result)
			if r.Error != nil {
				text = r.Error.Message
			}
			for _, l := range leaks {
				if strings.Contains(text, l) {
					t.Errorf("%s %s leaks %q: %s", tl.Name, args, l, text)
				}
			}
		}
	}
	// And the protocol-level errors.
	for _, body := range []string{`{not json`, `{"jsonrpc":"2.0","id":1,"method":"nope"}`, `{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"file:///etc/passwd"}}`} {
		_, b := mcpPost(t, e, secret, body)
		for _, l := range leaks {
			if strings.Contains(string(b), l) {
				t.Errorf("%s leaks %q: %s", body, l, b)
			}
		}
	}
}
