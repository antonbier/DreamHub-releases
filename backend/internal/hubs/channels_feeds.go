package hubs

import (
	"context"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/status"
)

// CodeBouquetInFeed warns, in the preview of renaming or deleting a bouquet,
// that feeds for other players carry it (params: feeds, n). A player's list
// changes or empties at its next refresh (docs/archive/PLAN_FEEDS.md, F4b).
const CodeBouquetInFeed = "channels.bouquetInFeed"

// CodeBouquetExists warns that another bouquet of the same kind has the name.
const CodeBouquetExists = "channels.bouquetExists"

// feedUse is one feed that reads the box the request is addressed to.
type feedUse struct {
	name string
	all  bool // the feed carries every bouquet of the box
	refs map[string]bool
}

// feedsUsing lists the feeds that carry bouquets of the box ctx addresses. A
// store that cannot be read means no feeds: this is a hint, never a reason to
// refuse a bouquet change.
func (h *Channels) feedsUsing(ctx context.Context) []feedUse {
	if h.Store == nil {
		return nil
	}
	feeds, err := h.Store.Feeds(ctx)
	if err != nil {
		return nil
	}
	id := box.Key(ctx)
	var out []feedUse
	for _, f := range feeds {
		for _, b := range f.Boxes {
			if b.Box != id {
				continue
			}
			u := feedUse{name: f.Name, all: len(b.Bouquets) == 0, refs: map[string]bool{}}
			for _, r := range b.Bouquets {
				u.refs[r] = true
			}
			out = append(out, u)
			break
		}
	}
	return out
}

// bouquetFeedWarning is the warning for changing or removing bouquet ref, or
// nil when no feed carries it (a feed with every bouquet does).
func (h *Channels) bouquetFeedWarning(ctx context.Context, ref string) []status.Problem {
	var names []string
	for _, f := range h.feedsUsing(ctx) {
		if f.all || f.refs[ref] {
			names = append(names, f.name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return []status.Problem{{Code: CodeBouquetInFeed, Params: map[string]any{"feeds": strings.Join(names, ", "), "n": len(names)}}}
}
