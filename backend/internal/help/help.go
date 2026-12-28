// Package help serves the user guide to the web UI, chapter by chapter, for
// the Help panel (docs/archive/PLAN_AFTER_0.11.md, H1). The guide is one Markdown file
// per language in the repository's docs/ folder; go:embed cannot reach out of
// the package, so the files are copied here (a test fails when a copy drifts).
//
// Headings carry an anchor in an HTML comment on the line after them
// (`<!-- help: recordings -->`). The id is the same in every language, so the
// panel can open "the section for this page" without knowing the words a
// translation used for the heading.
package help

import (
	"embed"
	"regexp"
	"strings"
	"sync"
)

//go:embed docs/*.md
var docsFS embed.FS

// Section is one part of a chapter: the text under a "###" heading, or the
// lead text of the chapter itself (then ID is the chapter's).
type Section struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Body is Markdown (headings above it removed).
	Body string `json:"body"`
}

// Chapter is a "##" heading with its sections.
type Chapter struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Sections []Section `json:"sections"`
}

// Guide is the whole guide in one language.
type Guide struct {
	Lang     string    `json:"lang"`
	Title    string    `json:"title"`
	Chapters []Chapter `json:"chapters"`
}

var (
	anchorRe = regexp.MustCompile(`^<!--\s*help:\s*([a-z0-9-]+)\s*-->\s*$`)
	numberRe = regexp.MustCompile(`^\d+\.\s+`)
	slugRe   = regexp.MustCompile(`[^a-z0-9]+`)
)

// Parse splits a guide into chapters and sections. Text before the first
// "##" heading is dropped (it is the title and the table of contents, which
// the panel builds itself).
func Parse(lang, md string) Guide {
	g := Guide{Lang: lang}
	var (
		chapter *Chapter
		cur     *Section
		body    []string
		fence   bool
		wait    bool // the line after a heading may carry its anchor
	)
	flush := func() {
		if cur == nil {
			return
		}
		cur.Body = strings.TrimSpace(strings.Join(body, "\n"))
		body = body[:0]
		// A chapter whose lead is empty has no lead section.
		if cur.Body == "" && chapter != nil && cur.ID == chapter.ID {
			cur = nil
			return
		}
		chapter.Sections = append(chapter.Sections, *cur)
		cur = nil
	}
	closeChapter := func() {
		flush()
		if chapter != nil {
			g.Chapters = append(g.Chapters, *chapter)
			chapter = nil
		}
	}
	for _, line := range strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "```") {
			fence = !fence
		}
		if !fence {
			if wait {
				wait = false
				if m := anchorRe.FindStringSubmatch(line); m != nil {
					if cur != nil {
						cur.ID = m[1]
						if chapter != nil && len(chapter.Sections) == 0 && cur.Title == chapter.Title && chapter.ID == "" {
							chapter.ID = m[1]
						}
					}
					continue
				}
			}
			switch {
			case strings.HasPrefix(line, "# "):
				g.Title = strings.TrimSpace(line[2:])
				continue
			case strings.HasPrefix(line, "## "):
				closeChapter()
				title := numberRe.ReplaceAllString(strings.TrimSpace(line[3:]), "")
				chapter = &Chapter{Title: title}
				cur = &Section{Title: title}
				wait = true
				continue
			case strings.HasPrefix(line, "### "):
				if chapter == nil {
					continue
				}
				flush()
				cur = &Section{Title: strings.TrimSpace(line[4:])}
				wait = true
				continue
			}
		}
		if cur != nil {
			body = append(body, line)
		}
	}
	closeChapter()
	// A heading without an anchor gets a slug of its title, so nothing is lost
	// when a new heading is added before its anchor is.
	for i := range g.Chapters {
		c := &g.Chapters[i]
		if c.ID == "" {
			c.ID = slug(c.Title)
		}
		for j := range c.Sections {
			if c.Sections[j].ID == "" {
				c.Sections[j].ID = slug(c.Sections[j].Title)
			}
		}
	}
	return g
}

func slug(s string) string {
	return strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

var (
	once   sync.Once
	guides map[string]Guide
)

func load() {
	guides = map[string]Guide{}
	for lang, file := range map[string]string{"en": "docs/user-guide.en.md", "de": "docs/user-guide.de.md"} {
		b, err := docsFS.ReadFile(file)
		if err != nil {
			panic(err)
		}
		guides[lang] = Parse(lang, string(b))
	}
}

// For returns the guide in the asked language. A language without a guide
// (Italian) gets the English one; Guide.Lang says which it is.
func For(lang string) Guide {
	once.Do(load)
	if g, ok := guides[strings.ToLower(strings.SplitN(lang, "-", 2)[0])]; ok {
		return g
	}
	return guides["en"]
}
