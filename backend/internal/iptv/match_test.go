package iptv

import (
	"reflect"
	"testing"
)

func TestNormalizeName(t *testing.T) {
	for in, want := range map[string]string{
		"Alpen Journal":     "alpen journal",
		"ALPEN JOURNAL HD":  "alpen journal",
		"Donau  Sport":      "donau sport",
		"Café Regional HD":  "cafe regional",
		"Cafe Regional":     "cafe regional",
		"Hafen News 2":      "hafen news 2",
		"Rock & Roll Radio": "rock roll radio",
		"Das Erste (HD)":    "das erste",
		"HD":                "hd", // a name that is only a tag keeps it
		"  ":                "",
	} {
		if got := NormalizeName(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func c(ref, name, id string) Candidate { return Candidate{Ref: ref, Name: name, GuideID: id} }

func TestSameChannel(t *testing.T) {
	cands := []Candidate{
		c("big:1", "Alpen Journal", "anchor.01"),    // 0
		c("mix:1", "Alpen Journal HD", "anchor.01"), // 1  same guide id
		c("small:1", "ALPEN JOURNAL", "anchor.01"),  // 2
		c("big:2", "Mond Kino", "anchor.03"),        // 3
		c("small:2", "Mond Kino HD", ""),            // 4  no id: joins by name
		c("big:3", "Sonnen Kino", "anchor.11"),      // 5
		c("mix:3", "Sonnen Kino 2", "anchor.12"),    // 6  other id, other name
		c("small:3", "Sonnen Kino", "anchor.11"),    // 7
		c("big:4", "Rhein Doku", ""),                // 8  no ids anywhere: same name
		c("mix:4", "RHEIN DOKU", ""),                // 9
		c("small:4", "Rhein Doku HD", "anchor.05"),  // 10 has an id, so 8 and 9 join it
	}
	got := SameChannel(cands, nil)
	want := [][]int{{0, 1, 2}, {3, 4}, {5, 7}, {6}, {8, 9, 10}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestSameChannelDoesNotGuess(t *testing.T) {
	// two channels share a name but have different ids; an entry with no id
	// and that name belongs to neither for sure
	cands := []Candidate{c("a", "Eins", "x.1"), c("b", "Eins", "x.2"), c("c", "Eins", "")}
	got := SameChannel(cands, nil)
	want := [][]int{{0}, {1}, {2}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	// radio and television do not join, not by id, not by name
	cands = []Candidate{c("a", "Nord Welle", "n.1"), {Ref: "b", Name: "Nord Welle", GuideID: "n.1", Radio: true},
		c("c", "Berg", ""), {Ref: "d", Name: "Berg", Radio: true}}
	got = SameChannel(cands, nil)
	want = [][]int{{0}, {1}, {2}, {3}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("radio: got %v want %v", got, want)
	}
}

func TestSameChannelSplit(t *testing.T) {
	cands := []Candidate{c("a", "Alpen Journal", "anchor.01"), c("b", "Alpen Journal HD", "anchor.01"), c("c", "Alpen Journal", "anchor.01")}
	got := SameChannel(cands, func(ref string) bool { return ref == "b" })
	want := [][]int{{0, 2}, {1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	// a split entry without an id does not join by name either
	cands = []Candidate{c("a", "Mond Kino", "k.1"), c("b", "Mond Kino HD", "")}
	got = SameChannel(cands, func(ref string) bool { return ref == "b" })
	if !reflect.DeepEqual(got, [][]int{{0}, {1}}) {
		t.Errorf("split without id: %v", got)
	}
}

func TestSameChannelEmptyNames(t *testing.T) {
	got := SameChannel([]Candidate{c("a", "", ""), c("b", " ", "")}, nil)
	if !reflect.DeepEqual(got, [][]int{{0}, {1}}) {
		t.Errorf("got %v", got)
	}
	if SameChannel(nil, nil) != nil && len(SameChannel(nil, nil)) != 0 {
		t.Error("nothing in, nothing out")
	}
}
