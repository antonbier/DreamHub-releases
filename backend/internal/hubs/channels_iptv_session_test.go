package hubs

import (
	"fmt"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"testing"
	"time"
)

// A list the screen keeps using must not expire 20 minutes after it was read:
// every use renews it; an unused one still goes.
func TestIPTVSessionRenewedByUse(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	h := &Channels{Now: func() time.Time { return now }}
	h.keepIPTV(&iptvSession{token: "a", userID: 1, read: now})
	for i := 0; i < 5; i++ {
		now = now.Add(iptvSessionTTL - time.Minute)
		if _, ok := h.iptvSession("a", store.User{ID: 1}); !ok {
			t.Fatalf("list gone after %d uses although it was in use", i)
		}
	}
	now = now.Add(iptvSessionTTL + time.Minute)
	if _, ok := h.iptvSession("a", store.User{ID: 1}); ok {
		t.Fatal("an unused list outlived its time")
	}
}

// A list made from a folder lives in a pool of its own: opening folders (the
// Bouquets handoff, a guide grid) must not push a provider's list out, or the
// next folder would find that provider "missing".
func TestIPTVFolderListsDoNotEvictProviderLists(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	h := &Channels{Now: func() time.Time { return now }}
	for _, tok := range []string{"a", "b", "c"} {
		h.keepIPTV(&iptvSession{token: tok, userID: 1, read: now, provider: "netcast:" + tok})
	}
	for _, tok := range []string{"f1", "f2", "f3", "f4"} {
		h.keepIPTV(&iptvSession{token: tok, userID: 1, read: now, folder: 7})
	}
	for _, tok := range []string{"a", "b", "c"} {
		if _, ok := h.iptvSession(tok, store.User{ID: 1}); !ok {
			t.Errorf("provider list %q was pushed out by folder lists", tok)
		}
	}
	if _, ok := h.iptvSession("f1", store.User{ID: 1}); ok {
		t.Error("the oldest folder list should have gone beyond its share")
	}
	if _, ok := h.iptvSession("f4", store.User{ID: 1}); !ok {
		t.Error("the newest folder list must stay")
	}
	// beyond a profile's share a new provider list pushes out the oldest one
	for i := 0; i < iptvPerUser-3; i++ {
		h.keepIPTV(&iptvSession{token: fmt.Sprintf("p%d", i), userID: 1, read: now, provider: "netcast:x"})
	}
	if _, ok := h.iptvSession("a", store.User{ID: 1}); !ok {
		t.Fatal("a list within the share must stay")
	}
	h.keepIPTV(&iptvSession{token: "d", userID: 1, read: now, provider: "netcast:d"})
	if _, ok := h.iptvSession("a", store.User{ID: 1}); ok {
		t.Error("the oldest provider list should have gone")
	}
}

// Five or six providers open at once (the Channels screen reads all that are
// ready) must not push each other out.
func TestIPTVSeveralProvidersStayOpen(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	h := &Channels{Now: func() time.Time { return now }}
	for i := 0; i < 6; i++ {
		h.keepIPTV(&iptvSession{token: fmt.Sprintf("t%d", i), userID: 1, read: now})
	}
	for i := 0; i < 6; i++ {
		if _, ok := h.iptvSession(fmt.Sprintf("t%d", i), store.User{ID: 1}); !ok {
			t.Errorf("list %d was pushed out", i)
		}
	}
}
