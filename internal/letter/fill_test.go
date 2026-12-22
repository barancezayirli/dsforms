package letter_test

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/letter"
)

// GRD-R21
func TestFillPutsAPersonIntoTheOwnersText(t *testing.T) {
	t.Parallel()
	ada := letter.Person{Name: "Ada", Email: "ada@example.com", Position: 42}
	for name, tc := range map[string]struct {
		text   string
		person letter.Person
		want   string
		owners string // what is left of the owner's own words
	}{
		"the name":              {"Hi {{name}}", ada, "Hi Ada", "Hi "},
		"the email and place":   {"{{email}} is #{{position}}", ada, "ada@example.com is #42", " is #"},
		"nothing to fill in":    {"no blanks here", ada, "no blanks here", "no blanks here"},
		"no text":               {"", ada, "", ""},
		"a blank nobody knows":  {"{{unknown}} stays", ada, "{{unknown}} stays", "{{unknown}} stays"},
		"the same one twice":    {"{{name}} and {{name}}", ada, "Ada and Ada", " and "},
		"one after the other":   {"{{name}}{{position}}", ada, "Ada42", ""},
		"nobody gave a name":    {"Hi {{name}}!", letter.Person{Email: "ada@example.com", Position: 1}, "Hi !", "Hi !"},
		"no longer on the list": {"Hi {{name}}, #{{position}}", letter.Person{Email: "ada@example.com"}, "Hi , #", "Hi , #"},
		"a name that is one":    {"Hi {{name}}, {{email}}", letter.Person{"{{email}}", "ada@example.com", 1}, "Hi {{email}}, ada@example.com", "Hi , "},
		"a name around a blank": {"{{name}}name}}", letter.Person{"{{", "ada@example.com", 1}, "{{name}}", "name}}"},
		"text on many lines":    {"Hi {{name}},\n\n{{position}}\n", ada, "Hi Ada,\n\n42\n", "Hi ,\n\n\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var all, owners strings.Builder
			for _, s := range letter.Fill(tc.text, tc.person) {
				all.WriteString(s.Text)
				if s.Own {
					owners.WriteString(s.Text)
				}
			}
			if all.String() != tc.want {
				t.Errorf("GRD-R21 it says %q, want %q", all.String(), tc.want)
			}
			if owners.String() != tc.owners {
				t.Errorf("GRD-D17 the owner's own words are %q, want %q", owners.String(), tc.owners)
			}
		})
	}
}
