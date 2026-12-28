package help

import (
	"os"
	"strings"
	"testing"
)

// The embedded guides are copies (go:embed cannot reach ../docs); they must not drift.
func TestEmbeddedGuidesAreTheDocs(t *testing.T) {
	for copyName, src := range map[string]string{
		"docs/user-guide.en.md": "../../../docs/USER_GUIDE.md",
		"docs/user-guide.de.md": "../../../docs/User_Guide_de.md",
		// The MCP server's copy (internal/mcp) too: a guide edit that only
		// refreshed this package's copy left that one stale for a week.
		"../mcp/docs/user-guide.md": "../../../docs/USER_GUIDE.md",
	} {
		a, err1 := os.ReadFile(copyName)
		b, err2 := os.ReadFile(src)
		if err1 != nil || err2 != nil {
			t.Fatalf("read %s / %s: %v %v", copyName, src, err1, err2)
		}
		if string(a) != string(b) {
			t.Errorf("%s differs from %s: run `cp %s backend/internal/help/%s`", copyName, src, strings.TrimPrefix(src, "../../../"), copyName)
		}
	}
}

// The ids the web UI opens (frontend/src/lib/helpTopics.ts) exist in every guide.
func TestEveryTopicOfThePanelExistsInBothLanguages(t *testing.T) {
	want := []string{"first-steps", "setup-assistant", "profiles", "tokens", "simple-view", "boxes", "home", "recordings", "library", "plex", "jellyfin", "series", "tv-guide", "live-tv", "radio",
		"timers", "recommendations", "ai-assistant", "ai-inbox", "channel-list", "iptv", "remote", "box-admin", "apps", "automations", "mcp", "tv-plugin", "troubleshooting"}
	for _, lang := range []string{"en", "de"} {
		have := map[string]bool{}
		g := For(lang)
		for _, c := range g.Chapters {
			have[c.ID] = true
			for _, s := range c.Sections {
				have[s.ID] = true
				if strings.TrimSpace(s.Body) == "" {
					t.Errorf("%s: section %q is empty", lang, s.ID)
				}
			}
		}
		for _, id := range want {
			if !have[id] {
				t.Errorf("%s guide has no section %q", lang, id)
			}
		}
		if len(g.Chapters) != 7 {
			t.Errorf("%s guide: %d chapters, want 7", lang, len(g.Chapters))
		}
	}
}

func TestParse(t *testing.T) {
	const md = "# Guide\n\nintro\n\n## 1. First\n<!-- help: first -->\n\nlead text\n\n### Part A\n<!-- help: part-a -->\nbody A\n\n```\n## not a heading\n```\n\n### Part B\nbody B\n\n## 2. Empty lead\n\n### Only\nx\n"
	g := Parse("en", md)
	if g.Title != "Guide" || len(g.Chapters) != 2 {
		t.Fatalf("got %+v", g)
	}
	c := g.Chapters[0]
	if c.ID != "first" || c.Title != "First" || len(c.Sections) != 3 {
		t.Fatalf("chapter 1 = %+v", c)
	}
	if c.Sections[0].ID != "first" || c.Sections[0].Body != "lead text" {
		t.Errorf("lead = %+v", c.Sections[0])
	}
	if c.Sections[1].ID != "part-a" || !strings.Contains(c.Sections[1].Body, "## not a heading") {
		t.Errorf("part a = %+v", c.Sections[1])
	}
	if c.Sections[2].ID != "part-b" { // no anchor: a slug of the title
		t.Errorf("part b id = %q", c.Sections[2].ID)
	}
	c2 := g.Chapters[1]
	if c2.ID != "empty-lead" || len(c2.Sections) != 1 || c2.Sections[0].ID != "only" {
		t.Errorf("chapter 2 = %+v", c2)
	}
}

func TestForFallsBackToEnglish(t *testing.T) {
	if got := For("it").Lang; got != "en" {
		t.Errorf("it -> %q, want en", got)
	}
	if got := For("de-AT").Lang; got != "de" {
		t.Errorf("de-AT -> %q, want de", got)
	}
}
