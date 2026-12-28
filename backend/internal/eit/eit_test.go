package eit

import (
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"time"
)

// The start of "20230101 2019 - VOX - Tomorrow Again.eit" from a real
// box: a film announced for 19:15 UTC on 1 January 2023, 2 h 20 min long.
func TestParse_RealFile(t *testing.T) {
	b, _ := hex.DecodeString("ce93ea29191500022000" + "00e94d106765720a15546f6d6f72726f")
	ev, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if !ev.Start.Equal(time.Date(2023, 1, 1, 19, 15, 0, 0, time.UTC)) || ev.Duration != 140*time.Minute || ev.ID != 0xce93 {
		t.Fatalf("event: %+v", ev)
	}
}

func TestParse_Refuses(t *testing.T) {
	if _, err := Parse([]byte{1, 2, 3}); err != ErrShort {
		t.Fatalf("short: %v", err)
	}
	// 0xFF is no BCD digit: undefined start/duration (a "running later" event).
	if _, err := Parse([]byte{0, 1, 0xff, 0xff, 0xff, 0xff, 0xff, 0x02, 0x20, 0x00}); err != ErrInvalid {
		t.Fatalf("invalid: %v", err)
	}
}

// "20260102 2203 - ORF1 HD - Mias Mantel.eit" from a real box: the
// extended text arrives in five descriptors that join into one text whose
// first line is the facts line the library reads the year from.
func TestParseText_RealFile(t *testing.T) {
	b, err := os.ReadFile("../../testdata/fixtures/mias_mantel.eit")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := ParseText(b)
	if err != nil {
		t.Fatal(err)
	}
	if tx.Name != "Mias Mantel" {
		t.Errorf("name %q", tx.Name)
	}
	if !strings.HasPrefix(tx.Extended, "(Drama, DEU 2022)\u008aWarmherzig und genau beobachtet erzählt") {
		t.Errorf("extended starts %q", tx.Extended[:min(60, len(tx.Extended))])
	}
	// The parts are joined without a gap: "…wird er auf eine Bewährungsprobe gestellt."
	if !strings.Contains(tx.Extended, "Mia will nämlich partout im Mantel") || !strings.HasSuffix(tx.Extended, "Regie: Nora Weiss\u008a94.00") {
		t.Errorf("extended does not join: %q", tx.Extended[len(tx.Extended)-60:])
	}
}

func TestParseText_Refuses(t *testing.T) {
	if _, err := ParseText([]byte{1, 2, 3}); err == nil {
		t.Error("a short file is refused")
	}
	// A descriptor that runs past the loop is ignored, not a panic.
	b := make([]byte, 20)
	b[10], b[11] = 0x00, 0x08
	b[12], b[13] = 0x4e, 0xff
	if tx, err := ParseText(b); err != nil || tx.Extended != "" {
		t.Errorf("%+v %v", tx, err)
	}
}

// "20240428 2013 - ZDF HD - Frische Brise im Hohen Moor.eit": ZDF splits the text
// inside a character (a part ends with the first byte of "ü"), so the parts
// must be joined before they are decoded; the facts line stays clean.
func TestParseText_SplitInsideACharacter(t *testing.T) {
	b, err := os.ReadFile("../../testdata/fixtures/frische_brise.eit")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := ParseText(b)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tx.Extended, "Fernsehfilm, Deutschland 2024\u008aLotta Brandt") {
		t.Fatalf("starts %q", tx.Extended[:50])
	}
	if strings.ContainsRune(tx.Extended, '\ufffd') || strings.Contains(tx.Extended, "Ã") {
		t.Errorf("a split character was decoded wrongly")
	}
}
