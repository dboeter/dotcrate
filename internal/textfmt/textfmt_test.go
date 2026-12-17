package textfmt

import "testing"

func TestHelpers(t *testing.T) {
	if Plural(1, "error") != "1 error" || Plural(2, "error") != "2 errors" || Plural(0, "change") != "0 changes" {
		t.Error("Plural")
	}
	if Short("0123456789abcdef") != "0123456789ab" || Short("abc") != "abc" {
		t.Error("Short")
	}
	if FirstLine("  one\ntwo", 0) != "one" || FirstLine("abcdefghij", 6) != "abc..." || FirstLine("héllo wörld", 8) != "héllo..." {
		t.Errorf("FirstLine: %q", FirstLine("héllo wörld", 8))
	}
}
