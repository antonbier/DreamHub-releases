package hubs

import (
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/library"
)

// F-056: the continue row keeps only what can be continued, and says when a
// card offers the next episode.
func TestTVContinueCards(t *testing.T) {
	film := func(title string, watched bool, offset int64) libItemView {
		return libItemView{Item: library.Item{Title: title, Type: "movie", ViewOffset: offset, Duration: 100, Ref: title}, Instance: "plex-1", Watched: watched}
	}
	episode := func(title string, watched bool, offset int64) libItemView {
		return libItemView{Item: library.Item{Title: "Ep", Type: "episode", ShowTitle: title, ParentIndex: 5, Index: 17, ViewOffset: offset, Duration: 100, Ref: title + "e"}, Instance: "plex-1", Watched: watched}
	}
	cards := tvContinueCards([]libItemView{
		film("Concert", true, 0),     // finished: not offered
		film("Half", false, 50),      // started: resumes
		episode("Show A", false, 40), // started episode: resumes
		episode("Show B", true, 0),   // finished episode: offers the next one
		episode("Show C", false, 0),  // not started: offers it as the next
	})
	if len(cards) != 4 {
		t.Fatalf("cards: %+v", cards)
	}
	if cards[0].T != "Half" || cards[0].W != 1 || cards[0].P != 50 || cards[0].Nx {
		t.Errorf("a started film resumes: %+v", cards[0])
	}
	if cards[1].T != "Show A" || cards[1].Nx || cards[1].P != 40 {
		t.Errorf("a started episode resumes: %+v", cards[1])
	}
	for _, c := range cards[2:] {
		if !c.Nx || c.W != 0 || c.P != 0 || c.N != "S5E17" {
			t.Errorf("an episode that is not under way offers the next one, without a percentage: %+v", c)
		}
	}
}
