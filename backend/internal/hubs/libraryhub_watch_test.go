package hubs

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCutOnLetterKeepsLettersWhole(t *testing.T) {
	if got := cutOnLetter("abcdef", 4); got != "abcd" {
		t.Fatalf("ascii: %q", got)
	}
	s := strings.Repeat("ä", 30) // two bytes each
	if got := cutOnLetter(s, 41); !utf8.ValidString(got) || len(got) != 40 {
		t.Fatalf("multi-byte: %q (%d)", got, len(got))
	}
	if !idsTooLong([]string{"tmdb:1", strings.Repeat("x", 65)}) || idsTooLong([]string{"tmdb:603"}) {
		t.Fatal("ids bound")
	}
}
