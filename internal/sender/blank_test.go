package sender_test

import (
	"os"
	"regexp"
	"testing"
	"unicode"

	"github.com/barancezayirli/formward/internal/sender"
)

// TestTheScriptKnowsTheSameBlanks: what counts as nothing where something is needed is written
// in the program and in its script, which asks nothing about an empty form. Both are asked about
// every sign there is, so neither can be changed alone.
func TestTheScriptKnowsTheSameBlanks(t *testing.T) { // GRD-D23
	t.Parallel()
	script, err := os.ReadFile("../../static/question.js")
	if err != nil {
		t.Fatal(err)
	}
	theirs := regexp.MustCompile(`(?m)^\s*var BLANK = /(.+)/;$`).FindAllSubmatch(script, -1)
	if len(theirs) != 1 {
		t.Fatalf("question.js has %d lines that say what is blank, want one", len(theirs))
	}
	// The same rule in Go's words: only the name of a sign by its number is written otherwise.
	blank, err := regexp.Compile(regexp.MustCompile(`\\u([0-9a-f]{4})`).ReplaceAllString(string(theirs[0][1]), `\x{$1}`))
	if err != nil {
		t.Fatal(err)
	}
	blanks := 0
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			continue // half of a sign, which no text of Go holds
		}
		if program, script := sender.IsBlank(r), blank.MatchString(string(r)); program != script {
			t.Errorf("%U is blank for the program: %v, and for the script: %v", r, program, script)
		} else if program {
			blanks++
		}
	}
	if blanks < 20 || !blank.MatchString("") || !blank.MatchString(" \u2003\ufeff\n") || blank.MatchString(" a ") {
		t.Errorf("%d signs are blank for both, and the script's rule is %s: this looks for the wrong thing", blanks, blank)
	}
}
