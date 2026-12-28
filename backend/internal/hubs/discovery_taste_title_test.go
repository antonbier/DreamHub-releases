package hubs

import "testing"

func TestTasteTitle(t *testing.T) {
	for in, want := range map[string]string{
		"Mias Mantel.mkv": "Mias Mantel",
		"20260608 2048 - RTL Television - Inselherz International.ts": "Inselherz International",
		"Tatort: Borowski": "Tatort: Borowski",
		"Film.MP4":         "Film",
		"Mission 2.0":      "Mission 2.0",
	} {
		if got := tasteTitle(in); got != want {
			t.Errorf("tasteTitle(%q) = %q, want %q", in, got, want)
		}
	}
}
