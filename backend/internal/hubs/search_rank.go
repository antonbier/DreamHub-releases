package hubs

import "strings"

// fold lower-cases s and drops the accents of the Latin letters a channel,
// recording or app name may carry, so "ä" is found by "a" and "Café" by
// "cafe"; "ß" becomes "ss", "æ" "ae". The search compares folded text only;
// what is shown stays as it is.
func fold(s string) string {
	s = strings.ToLower(s)
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	return foldAccents.Replace(s)
}

var foldAccents = strings.NewReplacer(
	"ä", "a", "à", "a", "á", "a", "â", "a", "ã", "a", "å", "a", "ā", "a", "æ", "ae",
	"ç", "c", "č", "c", "ć", "c", "ď", "d", "đ", "d",
	"è", "e", "é", "e", "ê", "e", "ë", "e", "ē", "e", "ě", "e", "ę", "e",
	"ì", "i", "í", "i", "î", "i", "ï", "i", "ī", "i",
	"ł", "l", "ñ", "n", "ń", "n", "ň", "n",
	"ö", "o", "ò", "o", "ó", "o", "ô", "o", "õ", "o", "ø", "o", "œ", "oe", "ō", "o",
	"ř", "r", "š", "s", "ś", "s", "ß", "ss", "ť", "t",
	"ü", "u", "ù", "u", "ú", "u", "û", "u", "ū", "u", "ů", "u",
	"ý", "y", "ÿ", "y", "ž", "z", "ź", "z", "ż", "z",
)

// foldContains says whether query (folded) is inside s, or, for a query of
// several words, whether every word is: "law order" finds "Law & Order", and
// "order law" does too.
func foldContains(s, query string) bool {
	fs, fq := fold(s), fold(query)
	if strings.Contains(fs, fq) {
		return true
	}
	words := strings.Fields(fq)
	if len(words) < 2 {
		return false
	}
	for _, w := range words {
		if !strings.Contains(fs, w) {
			return false
		}
	}
	return true
}

// longestWord is the longest word of query, what a search that only takes a
// substring (the box's EPG search) is asked for before the words are checked
// here.
func longestWord(query string) string {
	best := ""
	for _, w := range strings.Fields(query) {
		if len([]rune(w)) > len([]rune(best)) {
			best = w
		}
	}
	return best
}

// searchRank says how well name matches query, for ordering search results
// of a hub: 3 the name starts with it, 2 a word of the name does, 1 it is
// somewhere inside, 0 no match. query is lower-case and trimmed.
func searchRank(name, query string) int {
	n := fold(name)
	query = fold(query)
	i := strings.Index(n, query)
	switch {
	case i < 0:
		return 0
	case i == 0:
		return 3
	}
	for j := 1; j+len(query) <= len(n); j++ {
		if n[j:j+len(query)] == query && !isWordByte(n[j-1]) {
			return 2
		}
	}
	return 1
}

// isWordByte: a letter or digit (any byte of a multi-byte letter counts), so
// "ARD" in "Das Erste (ARD)" starts a word but "ard" in "Bernard" does not.
func isWordByte(b byte) bool {
	return b >= 0x80 || b >= '0' && b <= '9' || b >= 'a' && b <= 'z'
}
