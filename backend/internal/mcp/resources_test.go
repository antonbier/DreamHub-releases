package mcp

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// The embedded docs are copies (go:embed cannot reach ../docs); they must not drift.
func TestEmbeddedDocsMatchSource(t *testing.T) {
	for copyName, src := range map[string]string{
		"docs/user-guide.md":          "../../../docs/USER_GUIDE.md",
		"docs/building-extensions.md": "../../../docs/BUILDING_EXTENSIONS.md",
		"docs/extension-spec.md":      "../../../docs/EXTENSION_MANIFEST.md",
	} {
		a, err1 := os.ReadFile(copyName)
		b, err2 := os.ReadFile(src)
		if err1 != nil || err2 != nil {
			t.Fatalf("%s: %v %v", copyName, err1, err2)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("%s differs from %s: run `cp %s backend/internal/mcp/%s`", copyName, src, strings.TrimPrefix(src, "../../../"), copyName)
		}
	}
}

func TestStandardResources(t *testing.T) {
	reg := capability.NewRegistry()
	res := StandardResources(reg, func(context.Context, store.User) ([]hub.Status, error) {
		return []hub.Status{{ID: "timer", Enabled: true, Level: "available"}, {ID: "plex"}}, nil
	}, "9.9")
	if len(res) != 5 {
		t.Fatalf("resources: %d", len(res))
	}
	for _, r := range res {
		text := r.Text
		if r.Read != nil {
			var err error
			if text, err = r.Read(context.Background(), store.User{}); err != nil {
				t.Fatal(err)
			}
		}
		if strings.TrimSpace(text) == "" {
			t.Errorf("%s is empty", r.URI)
		}
		if !strings.HasPrefix(r.URI, "dreamhub://") || r.MimeType == "" || r.Description == "" {
			t.Errorf("%s incomplete", r.URI)
		}
	}
	facts, _ := res[4].Read(context.Background(), store.User{})
	for _, want := range []string{"9.9", "single tuner", "timer: available", "plex: off"} {
		if !strings.Contains(facts, want) {
			t.Errorf("facts lack %q:\n%s", want, facts)
		}
	}
}

func TestCapResource(t *testing.T) {
	long := strings.Repeat("é", MaxResourceBytes)
	got := capResource(long)
	if len(got) > MaxResourceBytes+200 || !strings.Contains(got, "[truncated") {
		t.Errorf("not capped: %d", len(got))
	}
	if !strings.HasPrefix(long, strings.SplitN(got, "\n\n[truncated", 2)[0]) {
		t.Error("cut inside a rune or altered text")
	}
	if capResource("short") != "short" {
		t.Error("short text altered")
	}
}

func TestStandardPrompts(t *testing.T) {
	ps := StandardPrompts()
	if len(ps) != 6 {
		t.Fatalf("prompts: %d", len(ps))
	}
	for _, p := range ps {
		args := map[string]string{}
		for _, a := range p.Arguments {
			if a.Required {
				args[a.Name] = "Tatort"
			}
		}
		msgs, err := p.Render(args)
		if err != nil || len(msgs) != 1 || msgs[0].Role != "user" {
			t.Fatalf("%s: %v %v", p.Name, msgs, err)
		}
		if strings.Contains(msgs[0].Content.Text, "{{") {
			t.Errorf("%s has an unfilled placeholder: %s", p.Name, msgs[0].Content.Text)
		}
		if p.Description == "" || len(msgs[0].Content.Text) > 4000 {
			t.Errorf("%s: description or size", p.Name)
		}
		if _, err := p.Render(map[string]string{p.Arguments[0].Name: strings.Repeat("x", maxPromptArg+1)}); err == nil {
			t.Errorf("%s accepts an over-long argument", p.Name)
		}
	}
	msgs, _ := ps[3].Render(map[string]string{"series": "  Tatort \n now "})
	if !strings.Contains(msgs[0].Content.Text, "Tatort now") {
		t.Errorf("whitespace not collapsed: %s", msgs[0].Content.Text)
	}
}
