package adf

import (
	"encoding/json"
	"testing"
	"unicode/utf8"
)

// FuzzTextRoundTrip asserts arbitrary (valid-UTF-8) text survives the ADF JSON
// round-trip intact — exercising JSON escaping of quotes, backslashes, control
// characters, HTML metacharacters, and multibyte runes.
func FuzzTextRoundTrip(f *testing.F) {
	for _, s := range []string{
		"hello", "", `quote" backslash\`, "<b>&amp;</b>", "emoji 🚀",
		"tab\tnewline\n", "null\x00byte", "  spaces  ",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			t.Skip() // json.Marshal lossily replaces invalid UTF-8 with U+FFFD
		}
		b, err := json.Marshal(Text(s))
		if err != nil {
			t.Fatalf("marshal %q: %v", s, err)
		}
		var n Node
		if err := json.Unmarshal(b, &n); err != nil {
			t.Fatalf("unmarshal %s: %v", b, err)
		}
		if n.Text != s {
			t.Errorf("text round-trip: in=%q out=%q (json=%s)", s, n.Text, b)
		}
		if n.Type != "text" {
			t.Errorf("type lost: %s", b)
		}
	})
}
