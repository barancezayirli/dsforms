package twenty_test

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/twenty"
)

// The note keeps what a visitor wrote as they typed it. The Twenty of these tests takes a note
// in the one form that keeps it on both versions, and refuses markdown.

// longest is as much as a form takes in one message (internal/handler/submit_fields.go).
const longest = 64 << 10

var written = map[string]string{
	"a link":              "see [click](https://evil.example/x), https://example.com/a and www.example.com",
	"an address":          "mail me: ada@example.com, <https://example.com/x>",
	"headings and lists":  "# Big\n## two\n- one\n* two\n1. three\n> said\n---",
	"blank lines":         "one\n\n\ntwo\n\n",
	"blanks in front":     "\n\n   three blanks\n\ta tab\t \n ",
	"HTML":                "<script>alert(1)</script>\n<b>bold</b> &amp; <img src=x onerror=alert(1)>\n<!-- gone? -->",
	"code":                "`tick` ```fence``` **b** \\ end \\\\ \\n",
	"JSON":                `[{"type":"paragraph","content":[{"type":"text","text":"x","styles":{}}]}]`,
	"direction":           "abc\u202ertl\u202c\u200f\u2066x\u2069\u200b\ufeff",
	"signs of no letters": "a\x01\x08\x0b\x1fb \u2028 \u2029 \u0085 \ufffe",
	"other scripts":       "日本語 العربية 👩‍👩‍👧 é e\u0301",
	"one line":            "Hello",
}

// TestANoteKeepsExactlyWhatWasTyped, a paragraph for each line.
func TestANoteKeepsExactlyWhatWasTyped(t *testing.T) { // ACT-AC18, design E23
	each(t, written, func(t *testing.T, d *driver, typed string) {
		p := grace("m1")
		p.Note, p.Title = typed, "Contact # [x](https://example.com) <b>"
		d.saves(p)
		if got := d.NoteText(d.the(notes)); got != typed {
			t.Errorf("ACT-AC18 the note is\n%q, want\n%q", got, typed)
		}
		d.texts("its title", d.the(notes), map[string]string{"title": p.Title})
	})
}

// TestLinesOfABrowserAreLines: a browser ends each with two signs.
func TestLinesOfABrowserAreLines(t *testing.T) { // ACT-AC18, design E23
	both(t, func(t *testing.T, d *driver) {
		p := grace("m1")
		p.Note = "one\r\n\r\ntwo\r\n"
		d.saves(p)
		if got := d.NoteText(d.the(notes)); got != "one\n\ntwo\n" {
			t.Errorf("ACT-AC18 the note is %q, want the lines one, a blank one, two and a blank one", got)
		}
	})
}

// TestAZeroCharacterCostsNoMessage: Twenty can't store it, so it alone is left out, wherever it
// was typed.
func TestAZeroCharacterCostsNoMessage(t *testing.T) { // ACT-AC18, design E23
	both(t, func(t *testing.T, d *driver) {
		p := twenty.Person{
			Message: "m1", Title: "Con\x00tact", Name: "Gra\x00ce Hopper\x00", Email: twenty.Typed{Label: "Em\x00ail", Text: "grace\x00@example.com"},
			Company: "\x00Ac\x00me", Note: "a\x00b\n\x00\nc", More: []twenty.More{more(jobTitle, "Role", "Admi\x00ral"), more(phones, "Pho\x00ne", "call\x00 me")},
		}
		for range 2 {
			d.saves(p)
		}
		d.texts("zero characters", d.the(people), map[string]string{"name.firstName": "Grace", "name.lastName": "Hopper", "jobTitle": "Admiral", "companyId": d.the(companies).ID()})
		d.texts("zero characters", d.the(companies), map[string]string{"name": "Acme"})
		d.texts("zero characters", d.the(notes), map[string]string{"title": "Contact"})
		d.keeps("ab\n\nc", "Phone", "call me")
	})
}

// TestANameOfZeroCharactersIsNobody, as one of blanks is.
func TestANameOfZeroCharactersIsNobody(t *testing.T) { // ACT-AC18, ACT-R8
	both(t, func(t *testing.T, d *driver) {
		_, err := d.save(twenty.Person{Message: "m1", Name: "\x00 \x00", Email: twenty.Typed{Text: "\x00"}, Note: "Hello"})
		d.ends("a name of zero characters", err, "nobody")
	})
}

// TestTheLongestTextOfAFormIsKept, in one line, and in as many as there can be.
func TestTheLongestTextOfAFormIsKept(t *testing.T) { // ACT-AC18, design E23
	each(t, map[string]string{
		"one line": strings.Repeat("word # [a](b) ", longest/14), "many words in lines": strings.Repeat("a line with <b>words</b>\n", longest/25),
	}, func(t *testing.T, d *driver, typed string) {
		p := grace("m1")
		p.Note = typed
		d.saves(p)
		if got := d.NoteText(d.the(notes)); got != typed {
			t.Errorf("ACT-AC18 of %d bytes the note keeps %d, or changes them", len(typed), len(got))
		}
	})
}

// TestWhateverIsTypedIsKept holds the rule for texts that nobody picked.
func TestWhateverIsTypedIsKept(t *testing.T) { // ACT-AC18, design E23
	both(t, func(t *testing.T, d *driver) {
		seed := uint64(time.Now().UnixNano())
		random := rand.New(rand.NewPCG(seed, 33))
		signs := []rune("ab \t\n\n\x00\\\"'`*_[]()<>#-+&%{}/:@.|~=\u202e\u200b\u2028é日👍\x7f\x1b")
		for range 100 {
			d := drive(t, d.Version())
			var typed strings.Builder
			for range random.IntN(60) {
				typed.WriteRune(signs[random.IntN(len(signs))])
			}
			typed.WriteString("x") // so that there is something to keep
			p := grace("m1")
			p.Note = typed.String()
			d.saves(p)
			if got, want := d.NoteText(d.the(notes)), strings.ReplaceAll(typed.String(), "\x00", ""); got != want {
				t.Fatalf("ACT-AC18 seed %d: the note is\n%q, want\n%q", seed, got, want)
			}
		}
	})
}
