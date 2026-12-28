package api

import "testing"

func TestLANHostPort(t *testing.T) {
	if got := LANHostPort("nonsense"); got != "" {
		t.Errorf("an address without a port gave %q", got)
	}
	// Whatever the machine's route is, the answer is empty or an IP with the port, never loopback.
	if got := LANHostPort(":8765"); got != "" && (len(got) < 7 || got[:4] == "127." || got[len(got)-5:] != ":8765") {
		t.Errorf("LANHostPort(:8765) = %q", got)
	}
}
