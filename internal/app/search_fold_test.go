package app

import "testing"

// The fast path and the regular expression find the same places.
func TestFoldedMatchesAsTheRegularExpression(t *testing.T) {
	texts := []string{
		"", "Kiss", "kiss KISS", "\u212aiss", "ki\u017fs", "Ärger ÄRGER ärger", "a\xffKiss\xfe", "[kiss]", "ki ss", "İkiss",
	}
	for _, q := range []string{"kiss", "KISS", "k", "s", "ärger", "ÄR", "[KISS", "\u212aISS", "x"} {
		f, err := foldQuery(q)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range texts {
			find := f.in([]byte(text))
			for pos := 0; pos <= len(text); pos++ {
				start, end, ok := find(pos)
				loc := f.re.FindStringIndex(text[pos:])
				if ok != (loc != nil) || ok && (start != pos+loc[0] || end != pos+loc[1]) {
					t.Errorf("%q in %q from %d: %d-%d %v, want %v", q, text, pos, start, end, ok, loc)
				}
			}
		}
	}
}
