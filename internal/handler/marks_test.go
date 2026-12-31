package handler

import (
	"fmt"
	"testing"
)

// TestAMarkGoesWithTheNameBeforeIt, and with nothing else; no letter of the sentence is lost.
func TestAMarkGoesWithTheNameBeforeIt(t *testing.T) { // UI2, org.suspended
	t.Parallel()
	name := Piece{Text: "a@example.com", Strong: true}
	for says, one := range map[string]struct {
		words []Piece
		want  string
	}{
		"a full stop":               {[]Piece{{Text: "To "}, name, {Text: "."}}, `[{To  } {a@example.com .} { }]`},
		"a comma":                   {[]Piece{name, {Text: ", the owner."}}, `[{a@example.com ,} { the owner. }]`},
		"a word":                    {[]Piece{name, {Text: " or "}, name}, `[{a@example.com } { or  } {a@example.com }]`},
		"a mark after a plain word": {[]Piece{{Text: "To"}, {Text: "."}}, `[{To } {. }]`},
		"an empty piece":            {[]Piece{name, {}}, `[{a@example.com } { }]`},
		"nothing":                   {nil, `[]`},
	} {
		var got []struct{ Text, Mark string }
		for _, m := range withMarks(one.words) {
			got = append(got, struct{ Text, Mark string }{m.Text, m.Mark})
		}
		if is := fmt.Sprint(got); is != one.want {
			t.Errorf("%s: %s, want %s", says, is, one.want)
		}
	}
}
