package match

import "testing"

// The index joins titles on Key alone (a GROUP BY). A wrong merge cannot
// happen on the corpus: whenever two corpus items get one key, Compare
// agrees they are one title. Items without an id never share a key.
func TestEqualKeysAreSureMatchesOnTheCorpus(t *testing.T) {
	for _, c := range corpus {
		ka := Key(c.a.Kind, "a", "1", c.a.IDs)
		kb := Key(c.b.Kind, "b", "1", c.b.IDs)
		if ka != kb {
			continue
		}
		if !Compare(c.a, c.b).Merge || Compare(c.a, c.b).Certainty != Sure {
			t.Errorf("%s: one key %q, but Compare says %+v", c.name, ka, Compare(c.a, c.b))
		}
	}
}
