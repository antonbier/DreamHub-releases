package ai

import (
	"github.com/antonbier/DreamHub/backend/internal/naming"

	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNotConfigured is returned when no API key was supplied.
var ErrNotConfigured = errors.New("ai: no API key configured")

// MaxItems caps the candidate list sent to the model — a full day across
// 30 channels can be several hundred events; DiscoveryHub narrows to a
// bouquet and a time window and picks fairly across its channels up to
// this many, so the cut here is a last-resort ceiling.
const MaxItems = 300

// maxPicks caps how many recommendations a single response can return,
// regardless of what the model claims.
const maxPicks = 8

const systemPrompt = `You are DreamHub's TV recommendation assistant. You will receive a JSON object with "candidates", a numbered list of upcoming broadcasts (today's EPG for the user's selected channels), and optionally "taste": what the user already records ("recordings"), follows as series ("series"), has planned ("timers") and searches for automatically ("autoTimers"). Recommend up to 8 candidates genuinely worth watching or recording. When a taste is given, favor candidates that fit it — same genres, topics, formats or people — but don't recommend the very shows the user already follows or has planned; find related things they might have missed. Favor variety over repeats of the same show. Respond with ONLY a JSON object of this exact shape: {"picks":[{"index":<integer index from the candidates>,"reason":"<one short sentence, same language as the titles; when a pick fits the taste, say which of the user's shows it relates to>"}]}. Only use indices that appear in the candidates. If nothing stands out, return {"picks":[]}.`

// maxTasteItems caps each taste list sent to the model.
const maxTasteItems = 40

// TaskClient runs the fixed tasks (recommend, suggest a name, explain a
// package) on whichever provider cfg names, through Chat — the same provider,
// key and budget as the Assistant (docs/archive/assistant/UX_PLAN.md, U1).
type TaskClient struct {
	// Wrap, when set, wraps every Chat before use: how the tasks draw from
	// the shared daily token budget (Budget.Wrap) and stop when it is spent.
	Wrap func(Chat) Chat
}

var _ Client = (*TaskClient)(nil)

type promptItem struct {
	Index           int    `json:"index"`
	Title           string `json:"title"`
	Description     string `json:"description,omitempty"`
	Channel         string `json:"channel"`
	StartUTC        string `json:"startUtc"`
	DurationMinutes int64  `json:"durationMinutes"`
}

type pick struct {
	Index  int    `json:"index"`
	Reason string `json:"reason"`
}

type picksResponse struct {
	Picks []pick `json:"picks"`
}

func (c *TaskClient) Recommend(ctx context.Context, cfg Config, items []EPGItem, taste Taste) ([]Recommendation, error) {
	if len(items) == 0 {
		return nil, nil
	}
	if len(items) > MaxItems {
		items = items[:MaxItems]
	}

	prompts := make([]promptItem, len(items))
	for i, it := range items {
		prompts[i] = promptItem{
			Index: i, Title: it.Title, Description: truncate(it.Description, 200), Channel: it.ServiceName,
			StartUTC: time.Unix(it.Start, 0).UTC().Format(time.RFC3339), DurationMinutes: it.Duration / 60,
		}
	}
	var tastePtr *Taste
	if !taste.Empty() {
		capped := Taste{
			Recordings: capList(taste.Recordings), Series: capList(taste.Series),
			Timers: capList(taste.Timers), AutoTimers: capList(taste.AutoTimers),
		}
		tastePtr = &capped
	}
	userContent, err := json.Marshal(struct {
		Candidates []promptItem `json:"candidates"`
		Taste      *Taste       `json:"taste,omitempty"`
	}{prompts, tastePtr})
	if err != nil {
		return nil, fmt.Errorf("ai: encoding candidate list: %w", err)
	}
	content, err := c.run(ctx, cfg, systemPrompt, string(userContent), 600)
	if err != nil {
		return nil, err
	}

	var picks picksResponse
	if err := json.Unmarshal(extractJSON(content), &picks); err != nil {
		return nil, fmt.Errorf("ai: parsing recommendation JSON: %w", err)
	}

	out := make([]Recommendation, 0, min(len(picks.Picks), maxPicks))
	for _, p := range picks.Picks {
		if len(out) >= maxPicks {
			break
		}
		if p.Index < 0 || p.Index >= len(items) {
			continue // grounding: never trust an out-of-range index
		}
		it := items[p.Index]
		out = append(out, Recommendation{
			Title: it.Title, ServiceReference: it.ServiceReference, ServiceName: it.ServiceName,
			Start: it.Start, Duration: it.Duration, Reason: p.Reason,
		})
	}
	return out, nil
}

// ErrInvalidAnswer means the model's answer didn't pass validation — it's
// dropped, never used half-way.
var ErrInvalidAnswer = errors.New("ai: the answer didn't pass validation")

const namePrompt = `You are DreamHub's recording-naming assistant. You receive one TV recording's real metadata as JSON (file name, broadcast title, description, channel, folder). Work out what it is and respond with ONLY a JSON object of this exact shape: {"title":"<series or film title>","year":<release year of a film, or 0>,"season":<season number or 0>,"episode":<episode number or 0>,"episodeTitle":"<episode title or empty>"}. Use the language and spelling of the metadata; don't translate titles. Only fill in what the metadata supports; use 0 or "" when unsure. For a series episode, leave "year" at 0.`

func (c *TaskClient) SuggestName(ctx context.Context, cfg Config, in NameInput) (naming.Fields, error) {
	in.Description = truncate(in.Description, 600)
	userContent, err := json.Marshal(in)
	if err != nil {
		return naming.Fields{}, err
	}
	content, err := c.run(ctx, cfg, namePrompt, string(userContent), 200)
	if err != nil {
		return naming.Fields{}, err
	}
	var f naming.Fields
	if err := json.Unmarshal(extractJSON(content), &f); err != nil || !f.Valid() {
		return naming.Fields{}, ErrInvalidAnswer
	}
	return f, nil
}

const namesPrompt = `You are DreamHub's recording-naming assistant. You receive a JSON list of TV recordings whose names the rules and the databases could not settle; each has "index", file name, broadcast title, description, channel, folder, the day it was recorded ("aired") and "candidates" (episodes the databases came close to). For each recording you can settle, work out what it is. Respond with ONLY a JSON object of this exact shape: {"answers":[{"index":<index>,"title":"<series or film title>","year":<release year of a film, or 0>,"season":<season number or 0>,"episode":<episode number or 0>,"episodeTitle":"<episode title or empty>","reason":"<one short sentence why>"}]}. Use the language and spelling of the metadata; don't translate titles. Only fill in what the metadata and candidates support; leave a recording out of the list when unsure, and never invent a season or episode. For a series episode, leave "year" at 0. Write the reason in the language of the description.`

type namesResponse struct {
	Answers []struct {
		Index        int    `json:"index"`
		Title        string `json:"title"`
		Year         int    `json:"year"`
		Season       int    `json:"season"`
		Episode      int    `json:"episode"`
		EpisodeTitle string `json:"episodeTitle"`
		Reason       string `json:"reason"`
	} `json:"answers"`
}

func (c *TaskClient) SuggestNames(ctx context.Context, cfg Config, in []NameInput) ([]NameAnswer, error) {
	if len(in) == 0 {
		return nil, nil
	}
	if len(in) > MaxNameBatch {
		in = in[:MaxNameBatch]
	}
	type row struct {
		Index int `json:"index"`
		NameInput
	}
	rows := make([]row, len(in))
	for i, n := range in {
		n.Description = truncate(n.Description, 400)
		if len(n.Candidates) > 5 {
			n.Candidates = n.Candidates[:5]
		}
		rows[i] = row{i, n}
	}
	userContent, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	content, err := c.run(ctx, cfg, namesPrompt, string(userContent), 150*len(in)+100)
	if err != nil {
		return nil, err
	}
	var resp namesResponse
	if err := json.Unmarshal(extractJSON(content), &resp); err != nil {
		return nil, ErrInvalidAnswer
	}
	var out []NameAnswer
	seen := map[int]bool{}
	for _, a := range resp.Answers {
		f := naming.Fields{Title: a.Title, Year: a.Year, Season: a.Season, Episode: a.Episode, EpisodeTitle: a.EpisodeTitle}
		if a.Index < 0 || a.Index >= len(in) || seen[a.Index] || !f.Valid() {
			continue
		}
		seen[a.Index] = true
		out = append(out, NameAnswer{Index: a.Index, Fields: f, Reason: truncate(strings.TrimSpace(a.Reason), 200)})
	}
	return out, nil
}

const explainPrompt = `You are DreamHub's package explainer, for a Dreambox/Enigma2 set-top box's admin page. You receive one apt package's name and apt's own (often terse) description as JSON. Explain in plain language, for a non-technical box owner, what it does and why it might be on the device — 1-3 short sentences. Respond with ONLY a JSON object of this exact shape: {"explanation":"<your answer>"}. Use the language of the description when it clearly isn't English; otherwise answer in English.`

func (c *TaskClient) ExplainPackage(ctx context.Context, cfg Config, name, description string) (string, error) {
	userContent, err := json.Marshal(struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}{name, truncate(description, 500)})
	if err != nil {
		return "", err
	}
	content, err := c.run(ctx, cfg, explainPrompt, string(userContent), 200)
	if err != nil {
		return "", err
	}
	var out struct {
		Explanation string `json:"explanation"`
	}
	if err := json.Unmarshal(extractJSON(content), &out); err != nil || out.Explanation == "" {
		return "", ErrInvalidAnswer
	}
	return out.Explanation, nil
}

// run sends one system + user pair to the configured provider and returns
// the answer text. ErrNotConfigured (and the like) come from NewChat before
// anything leaves the box.
func (c *TaskClient) run(ctx context.Context, cfg Config, system, user string, maxTokens int) (string, error) {
	chat, err := NewChat(cfg)
	if err != nil {
		return "", err
	}
	if c.Wrap != nil {
		chat = c.Wrap(chat)
	}
	resp, err := chat.Complete(ctx, Request{System: system, Messages: []Message{{Role: RoleUser, Content: user}}, MaxTokens: maxTokens})
	if err != nil {
		return "", err
	}
	if resp.Text == "" {
		return "", ErrEmptyAnswer
	}
	return resp.Text, nil
}

// extractJSON cuts the JSON object out of an answer: chat has no JSON mode,
// so a model may wrap it in a code fence or a sentence. What is not valid
// JSON stays that way and fails in the caller.
func extractJSON(s string) []byte {
	if i, j := strings.Index(s, "{"), strings.LastIndex(s, "}"); i >= 0 && j > i {
		return []byte(s[i : j+1])
	}
	return []byte(s)
}

func capList(l []string) []string {
	if len(l) > maxTasteItems {
		return l[:maxTasteItems]
	}
	return l
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
