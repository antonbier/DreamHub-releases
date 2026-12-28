package hubs

import (
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// shortEIT is a minimal .eit with only a short event descriptor (0x4D): a name and a text.
func shortEIT(name, text string) []byte {
	desc := append([]byte{'g', 'e', 'r', byte(len(name))}, name...)
	desc = append(desc, byte(len(text)))
	desc = append(desc, text...)
	loop := 2 + len(desc)
	b := []byte{0x00, 0x01, 0xea, 0x29, 0x19, 0x15, 0x00, 0x01, 0x30, 0x00, byte(loop >> 8 & 0x0f), byte(loop)}
	b = append(b, 0x4d, byte(len(desc)))
	return append(b, desc...)
}

// The .eit's short text is read only for a recording that has no guide text of its own (an import), and the library
// finds its film's genre, country and year there (S1c).
func TestTheIndexReadsTheEitShortTextOnlyWithoutAGuideText(t *testing.T) {
	m := recfs.NewMem(map[string]string{
		"/m/NoMeta.ts": "ts", "/m/NoMeta.eit": string(shortEIT("Glutheiße Teufel", "Glutheiße Teufel\nThriller, USA 1998")),
		"/m/WithMeta.ts": "ts", "/m/WithMeta.ts.meta": "1:0:0:0:0:0:0:0:0:0:\nMit Text\nDrama, DEU 2020\n1700000000\n", "/m/WithMeta.eit": string(shortEIT("Mit Text", "Mit Text\nThriller, USA 1998")),
		"/m/Nothing.ts": "ts",
	})
	by := map[string]indexEntry{}
	for _, e := range walkRecordings(m, []string{"/m"}) {
		by[e.Title] = e
	}
	if got := by["NoMeta"].Short; got != "Glutheiße Teufel\nThriller, USA 1998" {
		t.Errorf("no .meta: short text %q", got)
	}
	if got := by["Mit Text"].Short; got != "" {
		t.Errorf("a recording with guide text keeps it and ignores the short text: %q", got)
	}
	if got := by["Nothing"].Short; got != "" {
		t.Errorf("no .eit: %q", got)
	}
}
