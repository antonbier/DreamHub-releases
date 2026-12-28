package match

import "testing"

func TestGuessEpisode(t *testing.T) {
	for _, c := range []struct {
		in      []string
		s, e    int
		comment string
	}{
		{[]string{"Staffel 2, Folge 5: Der Fall"}, 2, 5, "german"},
		{[]string{"x", "S03E11"}, 3, 11, "sxe in the title"},
		{[]string{"Law & Order 2x05"}, 2, 5, "nxm"},
		{[]string{"Folge 7 von 22"}, 0, 7, "episode only"},
		{[]string{"3. Staffel"}, 3, 0, "season only"},
		{[]string{"Drama, USA 2011"}, 0, 0, "nothing"},
	} {
		if s, e := GuessEpisode(c.in...); s != c.s || e != c.e {
			t.Errorf("%s: got S%d E%d, want S%d E%d", c.comment, s, e, c.s, c.e)
		}
	}
}

// A recording the box named itself ("<date> <time> - <channel> - <title> - S04E03 - <name>") is the
// series by the title alone, not by the stamp and the channel before it (found on the reference box:
// the entry was called "20220712 2011 - RTLup - Law & Order_ Special Victims Unit").
func TestSeriesOfTitleDropsTheBoxsDateAndChannelStamp(t *testing.T) {
	for in, want := range map[string]string{
		"20220712 2011 - RTLup - Law & Order_ Special Victims Unit - S04E03 - Der Nachtengel_001": "Law & Order_ Special Victims Unit",
		"20220712 2011 - RTLup - Law & Order_ Special Victims Unit - 4x03":                        "Law & Order_ Special Victims Unit",
		"Sing deinen Song - S13E08 - Dein Cousin":                                               "Sing deinen Song",
	} {
		got, ok := SeriesOfTitle(in)
		if !ok || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, ok, want)
		}
	}
}
