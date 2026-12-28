package match

import (
	"regexp"
	"strings"
	"unicode"
)

// TitleForms are the comparable spellings of a title. Whole holds every variant of
// the full title; Halves the variants of the two sides of an
// "Original - Deutscher Titel" (empty when there is no such separator).
type TitleForms struct {
	Whole  []string
	Halves []string
}

var aliasSplit = regexp.MustCompile(`\s[-–—]\s`)
var trailingArticle = regexp.MustCompile(`(?i)^(.+?),\s*(the|der|die|das|ein|eine|a|an|le|la|les|il|lo)$`)

var articles = map[string]bool{
	"the": true, "der": true, "die": true, "das": true, "ein": true, "eine": true,
	"a": true, "an": true, "le": true, "la": true, "les": true, "il": true, "lo": true, "l": true,
}

var romans = map[string]string{"ii": "2", "iii": "3", "iv": "4", "v": "5", "vi": "6", "vii": "7", "viii": "8", "ix": "9", "x": "10"}

var foldRunes = map[rune]string{
	'ä': "a", 'à': "a", 'á': "a", 'â': "a", 'ã': "a", 'å': "a",
	'ö': "o", 'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o", 'ø': "o",
	'ü': "u", 'ù': "u", 'ú': "u", 'û': "u",
	'é': "e", 'è': "e", 'ê': "e", 'ë': "e",
	'í': "i", 'ì': "i", 'î': "i", 'ï': "i",
	'ç': "c", 'ñ': "n", 'ý': "y", 'ÿ': "y", 'š': "s", 'ž': "z", 'č': "c",
	'ß': "ss", 'œ': "oe", 'æ': "ae",
	'¹': "1", '²': "2", '³': "3",
}

// words lower-cases, folds accents, turns & into "and" and cuts the title into
// letter-and-digit words.
func words(s string) []string {
	s = strings.ReplaceAll(s, "&", " and ")
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range strings.ToLower(s) {
		if f, ok := foldRunes[r]; ok {
			cur.WriteString(f)
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

// Forms of a title; see docs/LIBRARY_MODEL.md part 4 for the rules.
func Forms(title string) TitleForms {
	var f TitleForms
	f.Whole = variants(title)
	if loc := aliasSplit.FindStringIndex(title); loc != nil {
		l, r := title[:loc[0]], title[loc[1]:]
		if !isEmpty(l) && !isEmpty(r) {
			f.Halves = append(variants(l), variants(r)...)
		}
	}
	return f
}

func variants(title string) []string {
	title = strings.TrimSpace(title)
	if m := trailingArticle.FindStringSubmatch(title); m != nil {
		title = m[2] + " " + m[1]
	}
	w := words(title)
	if len(w) == 0 {
		return nil
	}
	set := map[string]bool{}
	add := func(w []string) {
		if len(w) == 0 {
			return
		}
		set[strings.Join(w, " ")] = true
		set[strings.Join(w, "")] = true // compact: M*A*S*H, Mr. Robot
	}
	conj := make([]string, len(w))
	for i, x := range w {
		conj[i] = x
		if x == "und" || x == "et" || x == "e" {
			conj[i] = "and"
		}
	}
	for _, base := range [][]string{w, conj} {
		add(base)
		add(transliterate(base))
		for _, v := range [][]string{base, transliterate(base)} {
			if len(v) > 1 {
				if n, ok := romans[v[len(v)-1]]; ok {
					add(append(append([]string{}, v[:len(v)-1]...), n))
				}
			}
			if len(v) > 1 && articles[v[0]] {
				add(v[1:]) // a title that is only an article is not stripped
			}
		}
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	return out
}

// transliterate folds the "ae oe ue" spelling of umlauts the same way
// accents were folded, so Mädchen and Maedchen meet.
func transliterate(w []string) []string {
	out := make([]string, len(w))
	for i, x := range w {
		x = strings.NewReplacer("ae", "a", "oe", "o", "ue", "u").Replace(x)
		out[i] = x
	}
	return out
}
