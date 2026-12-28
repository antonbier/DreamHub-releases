package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The assistant tells the person where a proposal waits. That place is
// "AI Center → Inbox"; "AI Center → Inbox" no longer exists in the app.
func TestTextsForAssistantsNameTheInbox(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, old := range []string{"Discovery > Proposals", "Discovery → Proposals"} {
			if strings.Contains(string(b), old) {
				t.Errorf("%s still sends people to %q; the screen is AI Center → Inbox", f, old)
			}
		}
	}
	if !strings.Contains(DefaultInstructions, "AI Center → Inbox") {
		t.Errorf("the default instructions do not name the Inbox")
	}
}
