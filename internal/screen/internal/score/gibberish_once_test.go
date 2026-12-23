package score

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
)

// A word is one reason, however often it stands in a message: who writes an odd name as
// theirs and as their company's has one odd name.

// oddIn are the texts of a message that count as random letters.
func oddIn(t *testing.T, data map[string]string) (texts []string) {
	t.Helper()
	score, signals := asks(data)
	sum := 0
	for _, s := range signals {
		sum += s.Weight
		if s.Check == CheckGibberish {
			texts = append(texts, s.Match)
		}
	}
	if sum != score {
		t.Errorf("M3 %v scores %d, and its reasons give %d", data, score, sum)
	}
	return texts
}

func TestAWordOfRandomLettersCountsOnceInAMessage(t *testing.T) { // GRD-AC52, M3
	t.Parallel()
	const one, other = "Gfngfxr", "Viqymxz"
	for _, tt := range []struct {
		what string
		data map[string]string
		want []string
	}{
		{"in one field", map[string]string{"name": one}, []string{one}},
		{"in two", map[string]string{"name": one, "company": one}, []string{one}},
		{"in five", map[string]string{"name": one, "company": one, "city": one, "street": one, "message": one}, []string{one}},
		{"among other words", map[string]string{"company": one + " GmbH", "message": "Hello, this is " + one + " in Bonn"}, []string{one}},
		{"in other capitals", map[string]string{"company": "GFNGFXR", "name": "gfngfxr", "message": one}, []string{"GFNGFXR"}},
		{"with signs beside it", map[string]string{"company": one, "message": "Yours, (" + one + ").", "name": one + ","}, []string{one}},
		{"two words, one in each", map[string]string{"company": one, "name": other}, []string{one, other}},
		{"the second beside the first", map[string]string{"company": one, "name": one + " " + other}, []string{one, other}},
		{"both in both", map[string]string{"company": one + " " + other, "name": other + " " + one}, []string{one, other}},
	} {
		if got := oddIn(t, tt.data); !slices.Equal(got, tt.want) {
			t.Errorf("M3 %s, %v: these count as random letters: %q, want %q", tt.what, tt.data, got, tt.want)
		}
	}
}

// One person with one name fills in a form: in two fields, and in all of them.
func TestAMessageWithOneRealNameInSeveralFieldsIsNotHeld(t *testing.T) { // GRD-AC52, M3
	t.Parallel()
	forms := []func(name string) map[string]string{
		func(name string) map[string]string { return map[string]string{"name": name, "company": name} },
		func(name string) map[string]string {
			return map[string]string{"name": "Anna " + name, "message": "Hello, please call me back. " + name}
		},
		func(name string) map[string]string {
			return map[string]string{"name": name, "company": name + " GmbH", "address": strings.ToUpper(name) + ", 12", "message": "Yours, " + name + "."}
		},
	}
	for _, half := range halves {
		names, held, example := realNames(t, half.file), 0, ""
		for _, n := range names {
			if slices.ContainsFunc(forms, func(form func(string) map[string]string) bool { return holds(form(n.text)) }) {
				held++
				if half.named {
					example = ", such as with " + n.text
				}
			}
		}
		if held > 0 {
			t.Errorf("M3 %s: with %d of %d names a message is held, want none%s", half.file, held, len(names), example)
		}
	}
}

// Whoever fills every field with random letters of its own is held as before.
func TestARobotThatFillsInRandomLettersIsHeld(t *testing.T) { // GRD-AC52, M3
	t.Parallel()
	r := rand.New(rand.NewSource(2203))
	const tried = 2000
	held, two := 0, 0
	for range tried {
		data := map[string]string{}
		for _, field := range []string{"name", "company", "message"} {
			data[field] = randomLetters(r, 12, "mixed", false)
		}
		odd := 0
		for _, value := range data {
			if _, random := randomIn(value); random {
				odd++
			}
		}
		if odd >= 2 {
			two++
		}
		if holds(data) {
			held++
		}
	}
	if held != two || held*10 < tried*9 {
		t.Errorf("M3 %d of %d robots are held, want the %d with two random words, and at least 9 of 10", held, tried, two)
	}
}
