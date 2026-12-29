package fields

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestWhatCanNotBeSavedSaysWhyAtItsRow(t *testing.T) { // ACT-AC23, ACT-R13, design E43, E48
	t.Parallel()
	ok := Field{"name", Text, true}
	many := func(n int) (all []Field) {
		for i := range n {
			all = append(all, Field{fmt.Sprint("field ", i), Text, false})
		}
		return all
	}
	rows := func(names ...string) (all []Field) {
		for _, n := range names {
			all = append(all, Field{n, Text, false})
		}
		return all
	}
	for what, tt := range map[string]struct {
		list   []Field
		trap   string
		filled bool
		rows   []Why
		of     Why // of the trap
		none   Why // of the list
	}{
		"all is well":             {[]Field{ok, {"Größe", Number, false}}, "website", false, []Why{"", ""}, "", ""},
		"the usual trap":          {[]Field{ok}, "_honeypot", false, []Why{""}, "", ""},
		"a name twice":            {rows("a", "A", " a "), "w", false, []Why{"", SameName, SameName}, "", ""},
		"built of other signs":    {rows("Gr\u00f6\u00dfe", "Gro\u0308\u00dfe"), "w", false, []Why{"", ""}, "", ""},
		"no name and two lines":   {rows(" \u00a0", "a\nb", "a\u2028b"), "w", false, []Why{NoName, NameOneLine, NameOneLine}, "", ""},
		"our own":                 {rows("_redirect", "_SUBJECT", "_honeypot"), "w", false, []Why{OwnName, OwnName, OwnName}, "", ""},
		"the trap's":              {rows("Website"), "website", false, []Why{TrapsName}, "", ""},
		"a kind that is none":     {[]Field{{"a", "zz", false}}, "w", false, []Why{ofNoKind}, "", ""},
		"a 51st":                  {many(51), "w", false, append(make([]Why, 50), TooMany), "", ""},
		"none":                    {nil, "w", false, []Why{}, "", NoRows},
		"no trap":                 {[]Field{ok}, " ", false, []Why{""}, NoName, ""},
		"a trap of two lines":     {[]Field{ok}, "a\nb", false, []Why{""}, NameOneLine, ""},
		"our own for a trap":      {[]Field{ok}, "_Redirect", false, []Why{""}, OwnName, ""},
		"_subject for a trap":     {[]Field{ok}, "_subject", false, []Why{""}, OwnName, ""},
		"name for a trap":         {rows("x"), "NAME", false, []Why{""}, RealName, ""},
		"email for a trap":        {rows("x"), "Email", false, []Why{""}, RealName, ""},
		"message for a trap":      {rows("x"), "message", false, []Why{""}, RealName, ""},
		"a trap people filled in": {[]Field{ok}, "company", true, []Why{""}, RealName, ""},
	} {
		got := Check(Rules{List: tt.list}, tt.trap, tt.filled)
		if !slices.Equal(got.Rows, tt.rows) || got.Trap != tt.of || got.List != tt.none {
			t.Errorf("ACT-AC23 %s: rows %q, trap %q, list %q", what, got.Rows, got.Trap, got.List)
		}
		wrong := tt.of != "" || tt.none != "" || slices.ContainsFunc(tt.rows, func(w Why) bool { return w != "" })
		if got.Refused() != wrong || got.KeepStored() {
			t.Errorf("ACT-AC23 %s: refused %v, want %v", what, got.Refused(), wrong)
		}
		// Where any field is accepted the rows stop nothing, and the trap is judged as ever.
		any := Check(Rules{Any: true, List: tt.list}, tt.trap, tt.filled)
		rowsWrong := slices.ContainsFunc(tt.rows, func(w Why) bool { return w != "" })
		if any.Refused() != (tt.of != "") || any.KeepStored() != rowsWrong || any.Error() == "" {
			t.Errorf("ACT-AC23 %s, any field: refused %v, the stored list stays %v", what, any.Refused(), any.KeepStored())
		}
	}
}

func TestTheRequiredFieldsThatAMessageLacks(t *testing.T) { // ACT-AC25, design E49
	t.Parallel()
	list := only(Field{"name", Text, true}, Field{"phone", Text, true}, Field{"company", Text, true}, Field{"more", Long, false}, Field{"Größe", Number, true})
	got := list.Lacking(map[string]string{" NAME": "Ada", "company": ""})
	if want := []string{"phone", "Größe"}; !slices.Equal(got, want) {
		t.Errorf("ACT-AC25 it lacks %q, want %q", got, want)
	}
	list.Any = true
	if got := list.Lacking(nil); got != nil {
		t.Errorf("ACT-AC25 a form that accepts any field lacks %q", got)
	}
}

// TestARowThatIsSavedCanBeFilledIn: of every kind and every name that Check lets through, there is
// something that Judge takes. A form is never saved that refuses every message.
func TestARowThatIsSavedCanBeFilledIn(t *testing.T) { // ACT-AC23, ACT-AC25
	t.Parallel()
	const why Why = "The field email needs the kind Email or Text."
	for _, name := range []string{"email", "EMAIL", "Email", "e-mail", "mail", "name", "size", "Größe"} {
		for _, kind := range Kinds {
			row := Field{name, kind, true}
			refused := Check(Rules{List: []Field{row}}, "website", false).Rows[0]
			takes := false
			for _, typed := range []string{"ada@b.example", "400", "hello"} {
				_, wrong := only(row).Judge(sent(name, typed))
				takes = takes || len(wrong) == 0
			}
			if takes == (refused != "") || refused != "" && refused != why {
				t.Errorf("ACT-AC23 %+v can be filled in: %v, and it is refused for %q", row, takes, refused)
			}
		}
	}
}

func TestANameHasAMost(t *testing.T) { // ACT-AC23
	t.Parallel()
	const why Why = "At most 200 characters."
	for _, sign := range []string{"a", "ö", "名", "\U0001F600"} {
		most := strings.Repeat(sign, 200)
		for name, want := range map[string]Why{most: "", most + sign: why} {
			got := Check(Rules{List: []Field{{name, Text, false}}}, "website", false)
			trap := Check(Rules{List: []Field{{"size", Text, false}}}, name, false)
			if got.Rows[0] != want || trap.Trap != want {
				t.Errorf("ACT-AC23 of %d characters (%s) a field is refused for %q and a trap for %q, want %q", len([]rune(name)), sign, got.Rows[0], trap.Trap, want)
			}
		}
	}
}
