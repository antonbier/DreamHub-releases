package boxes

import (
	"context"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

func TestParseAddress(t *testing.T) {
	u, user, pass, has := ParseAddress("root:pw@192.168.1.55")
	if u != "http://192.168.1.55" || user != "root" || pass != "pw" || !has {
		t.Errorf("got %q %q %q %v", u, user, pass, has)
	}
	if u, _, _, has := ParseAddress("dreambox.lan:8080"); u != "http://dreambox.lan:8080" || has {
		t.Errorf("got %q %v", u, has)
	}
	if u, _, _, _ := ParseAddress("ftp://x"); u != "" {
		t.Errorf("not an http address: %q", u)
	}
	if u, _, _, _ := ParseAddress(""); u != "" {
		t.Errorf("empty: %q", u)
	}
}

// In the container image the first box is reached by address: its address is
// set (tested first) and saved like any other box's. Elsewhere it stays put.
func TestManagerUpdate_FirstBoxAddressOnlyInTheContainer(t *testing.T) {
	str := func(s string) *string { return &s }
	for _, remote := range []bool{false, true} {
		st, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		r := NewRegistry()
		b := store.Box{ID: "main", Name: "Dreambox"}
		r.Add(b, Clients{WC: mock.New()}, true)
		tested := 0
		m := &Manager{Store: st, Registry: r, MainRemote: remote, Factory: func(store.Box) (Clients, error) {
			tested++
			return Clients{WC: mock.New()}, nil
		}}
		e, err := m.Update(context.Background(), "main", Input{URL: str("192.168.1.55")})
		if remote {
			if err != nil || e.URL != "http://192.168.1.55" || tested < 2 { // tested, then connected
				t.Errorf("container: %+v %v (factory calls %d)", e.Box, err, tested)
			}
			saved, _ := st.Boxes(context.Background())
			if len(saved) == 0 || saved[0].URL != "http://192.168.1.55" {
				t.Errorf("the address is saved: %+v", saved)
			}
			if !e.Local {
				t.Error("the first box stays the registry's default entry")
			}
		} else if err != nil || e.URL != "" || tested != 0 {
			t.Errorf("elsewhere the address stays in the configuration: %+v %v", e.Box, err)
		}
	}
}
