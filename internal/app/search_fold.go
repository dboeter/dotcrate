package app

import (
	"bytes"
	"regexp"
	"unicode/utf8"
)

// folded finds a literal text ignoring case, by Unicode simple folding.
// The regular expression defines what matches. Where query and text
// allow it, the same match comes from a search in ASCII lower case,
// which is many times faster.
type folded struct {
	re    *regexp.Regexp
	lower []byte // the query in lower case; nil when it holds a byte beyond ASCII
}

func foldQuery(query string) (folded, error) {
	re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(query))
	if err != nil {
		return folded{}, err
	}
	f := folded{re: re}
	for i := range len(query) {
		if query[i] >= utf8.RuneSelf {
			return f, nil
		}
	}
	f.lower = lowerASCII([]byte(query))
	return f, nil
}

// in returns a function that finds the first match in data at or after
// pos, as offsets into data.
func (f folded) in(data []byte) func(pos int) (start, end int, ok bool) {
	// U+212A (Kelvin sign) and U+017F (long s) are the only runes beyond
	// ASCII that fold to an ASCII letter
	if f.lower == nil || bytes.Contains(data, []byte("\u212a")) || bytes.Contains(data, []byte("\u017f")) {
		return func(pos int) (int, int, bool) {
			loc := f.re.FindIndex(data[pos:])
			if loc == nil {
				return 0, 0, false
			}
			return pos + loc[0], pos + loc[1], true
		}
	}
	lower := lowerASCII(data)
	return func(pos int) (int, int, bool) {
		i := bytes.Index(lower[pos:], f.lower)
		return pos + i, pos + i + len(f.lower), i >= 0
	}
}

// lowerASCII copies b with A to Z in lower case; every offset stays.
func lowerASCII(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return out
}
