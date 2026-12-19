package readline

import (
	"strings"
	"testing"
)

// TestFreshLine covers the "always start the prompt on a fresh line" behavior:
// output without a trailing newline keeps its row, and a cursor already at the
// start of a line stays there rather than leaving a blank one behind.
func TestFreshLine(t *testing.T) {
	const cols = 20
	for _, tc := range []struct {
		name, before string
		want         []string
	}{
		{"empty screen", "", []string{"> "}},
		{"after a whole line", "done\r\n", []string{"done", "> "}},
		{"mid line", "no newline", []string{"no newline", "> "}},
		{"one column in", "x", []string{"x", "> "}},
		{"last column", strings.Repeat("x", cols-1), []string{strings.Repeat("x", cols-1), "> "}},
		{"exactly full row", strings.Repeat("x", cols), []string{strings.Repeat("x", cols), "> "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.HasPrefix(freshLine(cols), "\033[?7h") {
				t.Error("wrapping must be on before the spaces, or they erase the last line")
			}
			m := newMiniTerm(cols)
			m.write(tc.before + freshLine(cols) + "> ")
			if len(m.rows) != len(tc.want) {
				t.Fatalf("%d rows, want %d:\n%s", len(m.rows), len(tc.want), m.text())
			}
			for i, want := range tc.want {
				if got := strings.TrimRight(m.rowText(i), " "); got != strings.TrimRight(want, " ") {
					t.Errorf("row %d = %q, want %q", i, got, want)
				}
			}
		})
	}
	if got := freshLine(0); got != "\r\n" {
		t.Errorf("width unknown: %q could erase the last line, or leave the prompt on it", got)
	}
}
