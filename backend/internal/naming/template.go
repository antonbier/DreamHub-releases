package naming

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Templates are the user's naming schemes (Settings → Recordings): one for
// films and one for series episodes. A template is text with placeholders
// in braces and optional parts in square brackets:
//
//	{title}[ ({year})]
//	{title} - S{season:02}E{episode:02}[ - {episodeTitle}]
//
// Placeholders: {title}, {year}, {season}, {episode}, {episodeTitle},
// {channel}, {date} (the recording's day, YYYY-MM-DD), and Plex's id tags
// {tmdbId} / {tvdbId}, which render the whole tag ("{tmdb-1396}") or
// nothing when the id isn't known, and Jellyfin's and Emby's {tmdbTag} /
// {tvdbTag} ("[tmdbid-1396]", Emby "[tmdbid=1396]"). A special (season 0, episode 1+) renders
// its season as "00". Numbers take an
// optional zero-padding width: {season:02}. A bracketed part is left out
// entirely when any placeholder in it is empty (or 0) — so "( )" or a
// dangling " - " never ends up in a name. The result goes through
// Sanitize like every other name.
type Templates struct {
	Movie   string
	Episode string
	// Folder schemes (optional, "" = stay in the folder): where a batch
	// rename sorts films and episodes into, relative to the recording
	// folder — e.g. "{title}/Staffel {season:02}". See RenderFolder.
	FolderMovie   string
	FolderEpisode string
}

// Folder is the relative folder f goes into by the matching folder
// scheme, "" for none.
func (ts Templates) Folder(f Fields, x Extra) string {
	if f.IsEpisode() {
		return RenderFolder(ts.FolderEpisode, f, x)
	}
	return RenderFolder(ts.FolderMovie, f, x)
}

// The "Plex" preset (docs/RENAME_PLAN.md, R5): Plex's own naming, with the
// id tags in the folder names so Plex matches the show or film without
// guessing. Settings → Recordings offers it with the other presets
// (scheme.go), served by POST /media/naming/preview.
const (
	PlexMovieTemplate   = "{title}[ ({year})]"
	PlexEpisodeTemplate = "{title} - s{season:02}e{episode:02}[ - {episodeTitle}]"
	PlexFolderMovie     = "{title}[ ({year})][ {tmdbId}]"
	PlexFolderEpisode   = "{title}[ ({year})][ {tvdbId}]/Season {season:02}"
)

// The "Jellyfin / Emby" preset (docs/archive/PLAN_JELLYFIN.md, J6): both servers read
// the id from a folder name in square brackets, so the folder carries
// {tmdbTag} and the server matches the show or film without guessing. The
// tag's form follows the connected server (Extra.Emby). The file names are
// the same as Plex's season folders and "s01e01" files, which both read.
const (
	JellyfinMovieTemplate   = "{title}[ ({year})]"
	JellyfinEpisodeTemplate = "{title} - S{season:02}E{episode:02}[ - {episodeTitle}]"
	JellyfinFolderMovie     = "{title}[ ({year})][ {tmdbTag}]"
	JellyfinFolderEpisode   = "{title}[ ({year})][ {tmdbTag}]/Season {season:02}"
)

// Default templates: exactly what Fields.FileName has always produced.
const (
	DefaultMovieTemplate   = "{title}[ ({year})]"
	DefaultEpisodeTemplate = "{title} - S{season:02}E{episode:02}[ - {episodeTitle}]"
)

// Extra is what a template can use beyond Fields.
type Extra struct {
	Channel string
	Date    time.Time // zero: unknown
	// The show (or film) the recording is, as TMDB / TheTVDB know it: 0 =
	// unknown. ShowYear is a series' first-aired year, what {year} gives for
	// an episode (whose own Fields carry none).
	ShowYear int
	TMDBID   int64
	TVDBID   int64
	// Emby: the id tags {tmdbTag} / {tvdbTag} are written in Emby's form
	// ("[tmdbid=123]") instead of Jellyfin's ("[tmdbid-123]").
	Emby bool
}

// UsesShowFacts reports whether a scheme needs what only a database knows —
// a series' year or an id tag — so a batch only looks that up when it does.
func (ts Templates) UsesShowFacts() bool {
	for _, tpl := range []string{ts.Movie, ts.Episode, ts.FolderMovie, ts.FolderEpisode} {
		for _, name := range []string{"{tmdbId}", "{tvdbId}", "{tmdbTag}", "{tvdbTag}"} {
			if strings.Contains(tpl, name) {
				return true
			}
		}
	}
	return strings.Contains(ts.Episode, "{year") || strings.Contains(ts.FolderEpisode, "{year")
}

var placeholders = map[string]bool{
	"title": true, "year": true, "season": true, "episode": true, "episodeTitle": true, "channel": true, "date": true, "tmdbId": true, "tvdbId": true, "tmdbTag": true, "tvdbTag": true,
}

var numeric = map[string]bool{"year": true, "season": true, "episode": true}

// Template errors, as settings field error codes.
var (
	ErrTemplateSyntax      = errors.New("template_syntax")      // unbalanced or nested brackets/braces
	ErrTemplatePlaceholder = errors.New("template_placeholder") // an unknown placeholder
	ErrTemplateNoTitle     = errors.New("template_no_title")    // {title} must appear, outside brackets
	ErrTemplateNoEpisode   = errors.New("template_no_episode")  // an episode template needs {episode}
	ErrTemplateSlash       = errors.New("template_slash")       // no folders: names only
)

type token struct {
	text     string // literal text, or
	name     string // a placeholder
	width    int    // zero-padding width for numbers
	optional int    // index of the bracketed group, -1 outside
}

func parse(tpl string) ([]token, error) {
	if strings.ContainsAny(tpl, "/\\") {
		return nil, ErrTemplateSlash
	}
	var out []token
	group, groups := -1, 0
	for i := 0; i < len(tpl); {
		switch c := tpl[i]; c {
		case '[':
			if group >= 0 {
				return nil, ErrTemplateSyntax
			}
			group = groups
			groups++
			i++
		case ']':
			if group < 0 {
				return nil, ErrTemplateSyntax
			}
			group = -1
			i++
		case '{':
			end := strings.IndexByte(tpl[i:], '}')
			if end < 0 {
				return nil, ErrTemplateSyntax
			}
			spec := tpl[i+1 : i+end]
			name, pad, hasPad := strings.Cut(spec, ":")
			if !placeholders[name] {
				return nil, fmt.Errorf("%w: %s", ErrTemplatePlaceholder, name)
			}
			t := token{name: name, optional: group}
			if hasPad {
				w, err := strconv.Atoi(pad)
				if err != nil || !numeric[name] || w < 1 || w > 5 {
					return nil, fmt.Errorf("%w: %s", ErrTemplatePlaceholder, spec)
				}
				t.width = w
			}
			out = append(out, t)
			i += end + 1
		case '}':
			return nil, ErrTemplateSyntax
		default:
			j := i
			for j < len(tpl) && !strings.ContainsRune("[]{}", rune(tpl[j])) {
				j++
			}
			out = append(out, token{text: tpl[i:j], optional: group})
			i = j
		}
	}
	if group >= 0 {
		return nil, ErrTemplateSyntax
	}
	return out, nil
}

// CheckTemplate validates a template; episode says whether it's the
// episode template (which must contain {episode}).
func CheckTemplate(tpl string, episode bool) error {
	toks, err := parse(tpl)
	if err != nil {
		return err
	}
	title, ep := false, false
	for _, t := range toks {
		if t.name == "title" && t.optional < 0 {
			title = true
		}
		if t.name == "episode" {
			ep = true
		}
	}
	if !title {
		return ErrTemplateNoTitle
	}
	if episode && !ep {
		return ErrTemplateNoEpisode
	}
	return nil
}

func value(name string, width int, f Fields, x Extra) string {
	n := 0
	switch name {
	case "title":
		return f.Title
	case "episodeTitle":
		return f.EpisodeTitle
	case "channel":
		return x.Channel
	case "date":
		if x.Date.IsZero() {
			return ""
		}
		return x.Date.Format("2006-01-02")
	case "tmdbId":
		if x.TMDBID > 0 {
			return fmt.Sprintf("{tmdb-%d}", x.TMDBID)
		}
		return ""
	case "tvdbId":
		if x.TVDBID > 0 {
			return fmt.Sprintf("{tvdb-%d}", x.TVDBID)
		}
		return ""
	case "tmdbTag":
		return idTag("tmdb", x.TMDBID, x.Emby)
	case "tvdbTag":
		return idTag("tvdb", x.TVDBID, x.Emby)
	case "year":
		n = f.Year
		if n == 0 && f.IsEpisode() {
			n = x.ShowYear
		}
	case "season":
		n = f.Season
		if n == 0 && f.IsEpisode() { // a special: Plex's "Season 00"
			return fmt.Sprintf("%0*d", max(width, 1), 0)
		}
	case "episode":
		n = f.Episode
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%0*d", width, n)
}

// idTag is the id the way Jellyfin ("[tmdbid-123]") or Emby ("[tmdbid=123]")
// reads it from a folder name; "" when the id is unknown.
func idTag(provider string, id int64, emby bool) string {
	if id <= 0 {
		return ""
	}
	sep := "-"
	if emby {
		sep = "="
	}
	return fmt.Sprintf("[%sid%s%d]", provider, sep, id)
}

// Render builds a file name (without extension) from f with the template
// that fits it — the episode one when f is an episode. An invalid template
// falls back to the default, so a bad setting can't produce broken names.
func (ts Templates) Render(f Fields, x Extra) string {
	tpl, def := ts.Movie, DefaultMovieTemplate
	if f.IsEpisode() {
		tpl, def = ts.Episode, DefaultEpisodeTemplate
	}
	toks, err := parse(tpl)
	if err != nil || CheckTemplate(tpl, f.IsEpisode()) != nil {
		toks, _ = parse(def)
	}
	return render(toks, f, x)
}

// RenderChecked is Render that also says whether the name had to be cut to the
// length limit: what was cut may be an episode number or a year, whatever the
// scheme writes, so a caller that must not offer such a name asks here.
func (ts Templates) RenderChecked(f Fields, x Extra) (string, bool) {
	tpl, def := ts.Movie, DefaultMovieTemplate
	if f.IsEpisode() {
		tpl, def = ts.Episode, DefaultEpisodeTemplate
	}
	toks, err := parse(tpl)
	if err != nil || CheckTemplate(tpl, f.IsEpisode()) != nil {
		toks, _ = parse(def)
	}
	return sanitize(renderRaw(toks, f, x))
}

// render joins a parsed template's parts, dropping a bracketed group when
// any of its placeholders is empty, and sanitizes the result.
func render(toks []token, f Fields, x Extra) string { return Sanitize(renderRaw(toks, f, x)) }

// renderRaw joins the parts before they are sanitized.
func renderRaw(toks []token, f Fields, x Extra) string {
	dropped := map[int]bool{}
	for _, t := range toks {
		if t.name != "" && t.optional >= 0 && value(t.name, t.width, f, x) == "" {
			dropped[t.optional] = true
		}
	}
	var b strings.Builder
	for _, t := range toks {
		if t.optional >= 0 && dropped[t.optional] {
			continue
		}
		if t.name != "" {
			b.WriteString(value(t.name, t.width, f, x))
		} else {
			b.WriteString(t.text)
		}
	}
	return b.String()
}

// ErrFolderTemplate is a folder scheme that could leave the recording
// folder or has an empty segment.
var ErrFolderTemplate = errors.New("template_folder")

// CheckFolderTemplate validates a folder scheme ("{title}/Staffel
// {season:02}"): "" (don't move) or segments separated by "/", each a
// template like a name scheme's but without the {title} requirement. No
// leading slash, no "." or ".." segment — a folder scheme only ever goes
// deeper into the recording folder.
func CheckFolderTemplate(tpl string) error {
	if strings.TrimSpace(tpl) == "" {
		return nil
	}
	if strings.HasPrefix(tpl, "/") || strings.Contains(tpl, "\\") {
		return ErrFolderTemplate
	}
	for _, seg := range strings.Split(tpl, "/") {
		t := strings.TrimSpace(seg)
		if t == "" || t == "." || t == ".." {
			return ErrFolderTemplate
		}
		if _, err := parse(seg); err != nil {
			return err
		}
	}
	return nil
}

// RenderFolder builds the relative folder path a recording goes into by a
// folder scheme, "" for no move (an empty or invalid scheme). Each
// segment is rendered like a name and sanitized; a segment that comes out
// empty (every placeholder in it unknown) is left out.
func RenderFolder(tpl string, f Fields, x Extra) string {
	if CheckFolderTemplate(tpl) != nil || strings.TrimSpace(tpl) == "" {
		return ""
	}
	var out []string
	for _, seg := range strings.Split(tpl, "/") {
		toks, err := parse(seg)
		if err != nil {
			return ""
		}
		if s := render(toks, f, x); s != "" && s != "." && s != ".." {
			out = append(out, s)
		}
	}
	return strings.Join(out, "/")
}
