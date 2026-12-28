package hubs

import (
	"strings"
	"testing"
)

func TestShortDescCutsAtAWordWithAnEllipsis(t *testing.T) {
	if got := shortDesc("  A  short\ntext "); got != "A short text" {
		t.Fatalf("short text: %q", got)
	}
	long := strings.Repeat("word ", 100)
	got := shortDesc(long)
	if !strings.HasSuffix(got, "…") || len([]rune(got)) > tonightDescMax+1 {
		t.Fatalf("long text: %q", got)
	}
}
