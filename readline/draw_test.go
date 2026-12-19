package readline

import (
	"slices"
	"strings"
	"testing"
)

// miniTerm is a small terminal model used to verify the multi-line redraw. It
// implements only what draw emits — printable runes with xterm-style deferred
// wrap, CR, LF (column preserved, matching RavenTerminal), EL (\033[K / \033[0K),
// and cursor up/down/right — so a redraw bug shows up as duplicated rows.
type miniTerm struct {
	cols        int
	rows        [][]rune
	row, col    int
	wrapPending bool
}

func newMiniTerm(cols int) *miniTerm {
	return &miniTerm{cols: cols, rows: [][]rune{blankRow(cols)}}
}

func blankRow(cols int) []rune {
	r := make([]rune, cols)
	for i := range r {
		r[i] = ' '
	}
	return r
}

func (m *miniTerm) ensureRow(row int) {
	for len(m.rows) <= row {
		m.rows = append(m.rows, blankRow(m.cols))
	}
}

func (m *miniTerm) write(s string) {
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\r':
			m.col = 0
			m.wrapPending = false
			i++
		case c == '\n':
			m.row++ // LF preserves the column, like RavenTerminal's cursorIndex
			m.wrapPending = false
			m.ensureRow(m.row)
			i++
		case c == 0x1b:
			i += m.escape(s[i:])
		case c >= 0x20 && c < 0x7f:
			if m.wrapPending {
				m.row++
				m.col = 0
				m.wrapPending = false
				m.ensureRow(m.row)
			}
			m.ensureRow(m.row)
			m.rows[m.row][m.col] = rune(c)
			if m.col == m.cols-1 {
				m.wrapPending = true // deferred wrap
			} else {
				m.col++
			}
			i++
		default:
			i++
		}
	}
}

// escape applies one ESC sequence starting at s[0]==ESC and returns its length.
func (m *miniTerm) escape(s string) int {
	if len(s) < 2 || s[1] != '[' {
		if len(s) >= 2 {
			return 2 // two-byte escape, ignored
		}
		return 1
	}
	j := 2
	for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
		j++
	}
	if j >= len(s) {
		return len(s)
	}
	final := s[j]
	n := 1
	if param := s[2:j]; param != "" {
		// Only single numeric params are emitted by draw.
		v := 0
		ok := true
		for _, ch := range param {
			if ch < '0' || ch > '9' {
				ok = false
				break
			}
			v = v*10 + int(ch-'0')
		}
		if ok {
			n = v
		}
	}
	if final != 'h' { // setting a mode does not move the cursor
		m.wrapPending = false
	}
	switch final {
	case 'A': // cursor up
		m.row -= n
		if m.row < 0 {
			m.row = 0
		}
	case 'B': // cursor down
		m.row += n
		m.ensureRow(m.row)
	case 'C': // cursor forward
		m.col += n
		if m.col > m.cols-1 {
			m.col = m.cols - 1
		}
	case 'K': // erase in line: 0 (or default) clears cursor..end of row
		if param := s[2:j]; param == "" || param == "0" {
			for c := m.col; c < m.cols; c++ {
				m.rows[m.row][c] = ' '
			}
		}
	}
	return j + 1
}

// promptRows counts how many rows begin with the prompt — i.e. how many copies
// of the editable line are on screen.
func (m *miniTerm) promptRows(prompt string) int {
	n := 0
	for _, row := range m.rows {
		if strings.HasPrefix(strings.TrimRight(string(row), " "), strings.TrimRight(prompt, " ")) &&
			strings.TrimRight(string(row), " ") != "" {
			n++
		}
	}
	return n
}

func (m *miniTerm) text() string {
	var b strings.Builder
	for _, row := range m.rows {
		b.WriteString(strings.TrimRight(string(row), " "))
	}
	return b.String()
}

// TestDrawDoesNotWalkDownOnWrap is the regression test for the reported bug: a
// line wide enough to wrap must redraw in place, not leave a stacked copy of the
// prompt on every keystroke.
func TestDrawDoesNotWalkDownOnWrap(t *testing.T) {
	const cols = 20
	prompt := "> "
	r := &Readline{historyIdx: -1, prompt: prompt}

	term := newMiniTerm(cols)

	// Initial render of the empty prompt, exactly as ReadLine does.
	r.resetDrawState()
	term.write(r.renderEscapes(cols, []rune{}, 0, ""))

	// Type a line long enough to wrap several times, one character at a time.
	typed := "abcdefghijklmnopqrstuvwxyz0123456789" // 36 chars + 2 prompt = 3 rows
	line := []rune{}
	for _, ch := range typed {
		line = append(line, ch)
		term.write(r.renderEscapes(cols, line, len(line), ""))
	}

	if got := term.promptRows(prompt); got != 1 {
		t.Fatalf("prompt appears on %d rows, want 1 (line walked down the screen)", got)
	}
	if want := prompt + typed; term.text() != want {
		t.Fatalf("rendered screen = %q, want %q", term.text(), want)
	}
}

// TestDrawShrinksBackToOneRow checks that deleting a wrapped line back down
// leaves a single clean prompt row with no leftover wrapped content.
func TestDrawShrinksBackToOneRow(t *testing.T) {
	const cols = 20
	prompt := "> "
	r := &Readline{historyIdx: -1, prompt: prompt}
	term := newMiniTerm(cols)

	r.resetDrawState()
	term.write(r.renderEscapes(cols, []rune{}, 0, ""))

	// Grow to a wrapped line...
	full := []rune("this is a fairly long command line that wraps")
	for i := 1; i <= len(full); i++ {
		term.write(r.renderEscapes(cols, full[:i], i, ""))
	}
	// ...then delete it all.
	for i := range slices.Backward(full) {
		term.write(r.renderEscapes(cols, full[:i], i, ""))
	}

	if got := term.promptRows(prompt); got != 1 {
		t.Fatalf("after shrinking, prompt appears on %d rows, want 1", got)
	}
	// text() trims each row's trailing spaces, so the prompt's trailing space
	// drops; what matters is that nothing of the wrapped line remains.
	if want := strings.TrimRight(prompt, " "); term.text() != want {
		t.Fatalf("after shrinking, screen = %q, want just the prompt %q", term.text(), want)
	}
}

// row returns the trimmed text of one model row.
func (m *miniTerm) rowText(i int) string {
	if i >= len(m.rows) {
		return ""
	}
	return strings.TrimRight(string(m.rows[i]), " ")
}

// TestDrawMultiLinePaste renders a buffer holding embedded newlines (as a
// bracketed paste leaves it): each line lands on its own row starting at
// column 0, edits redraw in place, and deleting it all leaves one prompt row.
func TestDrawMultiLinePaste(t *testing.T) {
	const cols = 20
	prompt := "> "
	r := &Readline{historyIdx: -1, prompt: prompt}
	term := newMiniTerm(cols)

	r.resetDrawState()
	term.write(r.renderEscapes(cols, []rune{}, 0, ""))

	pasted := []rune("echo one\necho two\necho three")
	term.write(r.renderEscapes(cols, pasted, len(pasted), ""))
	for i, want := range []string{"> echo one", "echo two", "echo three"} {
		if got := term.rowText(i); got != want {
			t.Fatalf("row %d = %q, want %q", i, got, want)
		}
	}
	if term.row != 2 || term.col != len("echo three") {
		t.Fatalf("cursor at (%d,%d), want (2,%d)", term.row, term.col, len("echo three"))
	}

	// Move the cursor into the middle line and type a character there.
	pos := len("echo one\necho tw")
	term.write(r.renderEscapes(cols, pasted, pos, ""))
	if term.row != 1 || term.col != len("echo tw") {
		t.Fatalf("cursor at (%d,%d), want (1,%d)", term.row, term.col, len("echo tw"))
	}
	edited := append(append([]rune{}, pasted[:pos]...), append([]rune("X"), pasted[pos:]...)...)
	term.write(r.renderEscapes(cols, edited, pos+1, ""))
	if got := term.rowText(1); got != "echo twXo" {
		t.Fatalf("after edit row 1 = %q, want %q", got, "echo twXo")
	}
	if got := term.promptRows(prompt); got != 1 {
		t.Fatalf("prompt appears on %d rows, want 1", got)
	}

	// Delete everything: no stale rows remain.
	term.write(r.renderEscapes(cols, []rune{}, 0, ""))
	if want := strings.TrimRight(prompt, " "); term.text() != want {
		t.Fatalf("after clearing, screen = %q, want %q", term.text(), want)
	}
}

// TestDrawNewlineAfterFullRow covers a pasted line that exactly fills the
// terminal width before its newline: the deferred wrap must not add an empty
// row between it and the next line.
func TestDrawNewlineAfterFullRow(t *testing.T) {
	const cols = 10
	prompt := "> "
	r := &Readline{historyIdx: -1, prompt: prompt}
	term := newMiniTerm(cols)

	r.resetDrawState()
	term.write(r.renderEscapes(cols, []rune{}, 0, ""))

	line := []rune("12345678\nnext")
	term.write(r.renderEscapes(cols, line, len(line), ""))
	if got := term.rowText(0); got != "> 12345678" {
		t.Fatalf("row 0 = %q", got)
	}
	if got := term.rowText(1); got != "next" {
		t.Fatalf("row 1 = %q, want %q", got, "next")
	}
	if term.row != 1 || term.col != 4 {
		t.Fatalf("cursor at (%d,%d), want (1,4)", term.row, term.col)
	}

	// Cursor at the end of the full first row sits at column 0 of row 1.
	term.write(r.renderEscapes(cols, line, 8, ""))
	if term.row != 1 || term.col != 0 {
		t.Fatalf("cursor at (%d,%d), want (1,0)", term.row, term.col)
	}
}

// Wide characters take two cells and wrap whole; accents take none.
func TestLayoutCountsCells(t *testing.T) {
	for _, tc := range []struct {
		text     string
		row, col int
	}{
		{"abc", 0, 5},
		{"é日b", 0, 6},
		{"e\u0301b", 0, 4},
		{"日本語日", 0, 10}, // exactly full: the wrap is pending
		{"a日本語日", 1, 2}, // one cell left over, too narrow for the last
		{"🙂❯", 0, 5},
	} {
		runes := []rune(tc.text)
		if row, col := layout(10, 2, runes, len(runes)); row != tc.row || col != tc.col {
			t.Errorf("%q ends at %d,%d, want %d,%d", tc.text, row, col, tc.row, tc.col)
		}
	}

	// The cursor goes with the wide character it is on.
	r := newTestReadline()
	r.prompt = "> "
	if r.renderEscapes(10, []rune("a日本語日"), 4, ""); r.oldrow != 1 {
		t.Errorf("cursor on row %d, want 1, where the last character is", r.oldrow)
	}
}
