package titles

import "testing"

func TestFromFileName(t *testing.T) {
	for in, want := range map[string]string{
		"20230423 2115 - ORF1 HD - Falcon Has Landed.ts":                      "Falcon Has Landed",
		"20230921 0052 - ProSieben - Unmasked_ Wie gefährlich ist es.ts":    "Unmasked: Wie gefährlich ist es",
		"20230409 2142 - SRF zwei HD - Last Orbit - Aufbruch zum Mars.ts": "Last Orbit - Aufbruch zum Mars",
		"Lucky Rich":       "Lucky Rich",
		"Mias Mantel.mkv": "Mias Mantel.mkv",
	} {
		if got := FromFileName(in); got != want {
			t.Errorf("FromFileName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMatches(t *testing.T) {
	if !Matches("Tatort: Borowski", "Tatort") || Matches("Tatort-Reiniger", "Tatort") {
		t.Error("Matches")
	}
}
