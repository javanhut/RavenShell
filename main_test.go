package main

import (
	"os"
	"testing"

	"ravenshell/evaluator"
)

func TestRunSourceReturnsStatusAndExitRequest(t *testing.T) {
	e := evaluator.New()
	if got := runSource(e, "definitely_missing_raven_command", ""); got.status != 127 {
		t.Fatalf("missing command status = %d, want 127", got.status)
	}
	if got := runSource(evaluator.New(), "exit(7)", ""); got.status != 7 || !got.exitRequested {
		t.Fatalf("exit result = %+v, want status 7 and exit request", got)
	}
	if got := runSource(evaluator.New(), "x = [1][4]", ""); got.status != 1 {
		t.Fatalf("runtime error status = %d, want 1", got.status)
	}
}

func TestInputIncomplete(t *testing.T) {
	cases := []struct {
		src  string
		want bool
		note string
	}{
		// Complete inputs.
		{"echo hi", false, "plain command"},
		{`echo "hello world"`, false, "balanced double quote"},
		{"print \"\"\"hello\nworld\"\"\"", false, "balanced triple quote"},
		{"echo 'literal'", false, "balanced single quote"},
		{`echo 'crow'\''s file'`, false, "escaped apostrophe between quoted parts"},
		{`echo 'crow\'s file'`, false, "escaped apostrophe in single quotes"},
		{`echo 'crow'"'"'s file'`, false, "mixed quoting"},
		{`echo \" \' \( \| \\`, false, "escaped syntax is literal"},
		{`echo 'crow'\''s
file'`, false, "continued single quote closed on second line"},
		{`echo 'crow'\''s' \
"file"`, false, "line splice after escaped apostrophe"},
		{"for x in [1, 2] { echo x }", false, "balanced brackets/braces"},
		{"echo foo &", false, "trailing single & is background (complete)"},
		{"echo a && echo b", false, "&& with a right-hand side"},
		{"echo a | cat", false, "pipe with a right-hand side"},
		{"echo a #b", false, "trailing comment is not a trailing operator"},

		// Incomplete: unbalanced brackets / strings.
		{`echo "unterminated`, true, "open double quote"},
		{"print \"\"\"unterminated", true, "open triple quote"},
		{"echo 'unterminated", true, "open single quote"},
		{`echo 'crow'\''s`, true, "open quote after escaped apostrophe"},
		{`echo 'crow\'`, true, "escaped apostrophe does not close quote"},
		{`echo 'crow'\''s
file`, true, "still open on second line"},
		{`echo \\"open`, true, "escaped backslash leaves quote active"},
		{`echo \# "open`, true, "escaped hash does not start comment"},
		{"for x in [1, 2] {", true, "open brace"},
		{"echo (1 + 2", true, "open paren"},
		{"echo [1, 2", true, "open bracket"},

		// Incomplete: trailing continuation operators.
		{"echo a \\", true, "trailing line-continuation backslash"},
		{"echo hi |", true, "trailing pipe"},
		{"echo hi ||", true, "trailing logical or"},
		{"echo a &&", true, "trailing logical and"},
		{"echo a |   ", true, "trailing pipe with trailing whitespace"},
		{"echo a | # note", true, "trailing pipe before a comment"},
	}

	for _, c := range cases {
		if got := inputIncomplete(c.src); got != c.want {
			t.Errorf("inputIncomplete(%q) = %v, want %v (%s)", c.src, got, c.want, c.note)
		}
	}
}

func TestQuotedPaths(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("RAVEN_QUOTE_TEST", "mixed")
	for _, tc := range []struct{ word, name string }{
		{`'crow'\''s file'`, "crow's file"},
		{`'raven\'s file'`, "raven's file"},
		{`'literal $RAVEN_QUOTE_TEST'"'$RAVEN_QUOTE_TEST"`, "literal $RAVEN_QUOTE_TEST'mixed"},
	} {
		src := "print " + tc.word + " > " + tc.word
		if result := runSource(evaluator.New(), src, ""); result.status != 0 {
			t.Errorf("%q returned status %d", src, result.status)
			continue
		}
		got, err := os.ReadFile(tc.name)
		if err != nil {
			t.Error(err)
		} else if string(got) != tc.name+"\n" {
			t.Errorf("%q wrote %q, want %q", src, got, tc.name+"\n")
		}
	}
}
