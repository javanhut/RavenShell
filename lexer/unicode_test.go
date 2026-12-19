package lexer

import (
	"ravenshell/token"
	"testing"
)

// A character outside ASCII is part of the word it is in, byte for byte,
// whichever bytes it has: some, read alone, are letters, spaces or neither.
func TestUnicodeWordsStayWhole(t *testing.T) {
	for _, word := range []string{"café", "é日本", "à", "Å", "x🙂y", "naïve-été", "日", "\u00a0"} {
		l := NewLexer("echo " + word + " end")
		l.NextToken()
		for _, want := range []string{word, "end"} {
			if tok := l.NextToken(); tok.Type != token.IDENT || tok.Literal != want {
				t.Errorf("%q: got %s %q, want %q", word, tok.Type, tok.Literal, want)
			}
		}
	}
}
