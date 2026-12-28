package mcp

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

//go:embed docs/*.md
var docsFS embed.FS

//go:embed prompts/*.md
var promptsFS embed.FS

// MaxResourceBytes caps what resources/read returns (the small box and the
// client's context both pay for it). Longer text is cut with a notice.
const MaxResourceBytes = 256 * 1024

// maxPromptArg caps one prompt argument; arguments are typed by the person in
// their client but are still placed into the model's input.
const maxPromptArg = 500

func mustDoc(name string) string {
	b, err := docsFS.ReadFile("docs/" + name)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// StandardResources returns the resources of M3: the user guide, the
// extension guide, the capability catalog (built when read, so it matches the
// registry) and a "facts about this box" page. statuses may be nil.
func StandardResources(caps *capability.Registry, statuses func(context.Context, store.User) ([]hub.Status, error), version string) []Resource {
	return []Resource{
		{URI: "dreamhub://docs/user-guide", Name: "user-guide", MimeType: "text/markdown",
			Description: "The DreamHub user guide: what each hub does and how the household uses it.", Text: mustDoc("user-guide.md")},
		{URI: "dreamhub://docs/building-extensions", Name: "building-extensions", MimeType: "text/markdown",
			Description: "How to build an extension for DreamHub and which kind fits.", Text: mustDoc("building-extensions.md")},
		{URI: "dreamhub://docs/extension-spec", Name: "extension-spec", MimeType: "text/markdown",
			Description: "The declarative extension manifest format: sources, actions, widgets and limits, and how to use the extension tools.", Text: mustDoc("extension-spec.md")},
		{URI: "dreamhub://catalog", Name: "catalog", MimeType: "application/json",
			Description: "Every capability (read, plan, event) with its input and output schema.",
			Read:        func(context.Context, store.User) (string, error) { return catalogJSON(caps) }},
		{URI: "dreamhub://facts", Name: "facts", MimeType: "text/markdown",
			Description: "Facts about this box: model, tuner, what it cannot do, which hubs are on.",
			Read: func(ctx context.Context, u store.User) (string, error) {
				return factsPage(ctx, u, statuses, version)
			}},
	}
}

func catalogJSON(caps *capability.Registry) (string, error) {
	type item struct {
		ID          string         `json:"id"`
		Kind        string         `json:"kind"`
		Hub         string         `json:"hub"`
		Title       string         `json:"title"`
		Description string         `json:"description"`
		Sensitive   bool           `json:"sensitive,omitempty"`
		Input       map[string]any `json:"input,omitempty"`
		Output      map[string]any `json:"output,omitempty"`
	}
	list := []item{}
	if caps != nil {
		for _, e := range caps.List() {
			it := item{ID: e.ID, Kind: string(e.Kind), Hub: e.Hub, Title: e.Title, Description: e.Description, Sensitive: e.Sensitive}
			if e.Input != nil {
				it.Input = e.Input.JSON()
			}
			if e.Output != nil {
				it.Output = e.Output.JSON()
			}
			list = append(list, it)
		}
	}
	b, err := json.MarshalIndent(map[string]any{"capabilities": list}, "", " ")
	return string(b), err
}

func factsPage(ctx context.Context, u store.User, statuses func(context.Context, store.User) ([]hub.Status, error), version string) (string, error) {
	var b strings.Builder
	b.WriteString("# Facts about this box\n\n")
	b.WriteString("- DreamHub version: " + version + "\n")
	b.WriteString("- Device: a Dreambox (Enigma2, DreamOS) with DreamHub running beside its own web interface.\n")
	b.WriteString("- Tuner: a single tuner. Two recordings on different transponders at the same time clash.\n")
	b.WriteString("- Video: no transcoding of live TV; the box cannot do it.\n")
	b.WriteString("- Times: tools return Unix seconds in UTC; show the person local time.\n")
	b.WriteString("- Changes: assistants can only propose; a person confirms in DreamHub (AI Center → Inbox).\n")
	if statuses != nil {
		all, err := statuses(ctx, u)
		if err != nil {
			return "", err
		}
		sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
		b.WriteString("\n## Hubs\n\n")
		for _, s := range all {
			state := "off"
			if s.Enabled {
				state = fmt.Sprint(s.Level)
			}
			b.WriteString("- " + s.ID + ": " + state + "\n")
		}
	}
	return b.String(), nil
}

// capResource cuts text at MaxResourceBytes on a rune boundary.
func capResource(s string) string {
	if len(s) <= MaxResourceBytes {
		return s
	}
	cut := MaxResourceBytes
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut] + "\n\n[truncated: the text is longer than the server sends in one read]\n"
}

func promptText(name string) string {
	b, err := promptsFS.ReadFile("prompts/" + name + ".md")
	if err != nil {
		panic(err)
	}
	return string(b)
}

// fill replaces {{key}} by the argument (trimmed, capped, single-line
// whitespace collapsed); a missing optional argument becomes a neutral default.
func fill(tmpl string, args map[string]string, defaults map[string]string) (string, error) {
	for k, v := range args {
		if len([]rune(v)) > maxPromptArg {
			return "", fmt.Errorf("argument %s is longer than %d characters", k, maxPromptArg)
		}
	}
	for k, d := range defaults {
		v := strings.Join(strings.Fields(args[k]), " ")
		if v == "" {
			v = d
		}
		tmpl = strings.ReplaceAll(tmpl, "{{"+k+"}}", v)
	}
	return strings.TrimSpace(tmpl), nil
}

func userPrompt(name, desc, file string, arg ...PromptArgument) Prompt {
	defaults := map[string]string{}
	for _, a := range arg {
		d := ""
		switch a.Name {
		case "when":
			d = "in the next seven days"
		}
		defaults[a.Name] = d
	}
	tmpl := promptText(file)
	return Prompt{Name: name, Description: desc, Arguments: arg,
		Render: func(args map[string]string) ([]PromptMessage, error) {
			text, err := fill(tmpl, args, defaults)
			if err != nil {
				return nil, err
			}
			return []PromptMessage{{Role: "user", Content: Content{Type: "text", Text: text}}}, nil
		}}
}

// StandardPrompts returns the prompt templates of M3. The text is English;
// the client's model answers in the person's language.
func StandardPrompts() []Prompt {
	return []Prompt{
		userPrompt("week", "Week ahead: what to know about the programme and my timers.", "week",
			PromptArgument{Name: "when", Description: "Period, e.g. \"next week\" (default: the next seven days)"},
			PromptArgument{Name: "focus", Description: "Anything to pay special attention to"}),
		userPrompt("make_room", "Find recordings that could go and propose a clean-up.", "make-room",
			PromptArgument{Name: "keep", Description: "What must be kept"}),
		userPrompt("why_not_recorded", "Explain why a programme was not recorded.", "why-not-recorded",
			PromptArgument{Name: "what", Description: "The programme, channel and day", Required: true}),
		userPrompt("record_series", "Set up recording for a series without clashes.", "record-series",
			PromptArgument{Name: "series", Description: "Series title", Required: true},
			PromptArgument{Name: "rules", Description: "Preferences, e.g. new episodes only"}),
		userPrompt("write_rule", "Write an automation rule (loads the catalog first).", "write-rule",
			PromptArgument{Name: "goal", Description: "What should happen, in your own words", Required: true}),
		userPrompt("build_extension", "Build an extension (loads the extension guide first).", "build-extension",
			PromptArgument{Name: "goal", Description: "What the extension should do", Required: true}),
	}
}
