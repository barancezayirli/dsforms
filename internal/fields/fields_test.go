package fields

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/sender"
)

// What is typed here stands on the left, and what must come of it was worked out from the task
// (ACT-R12, design E26, E27 and E45), never from what the code gives.

// only is a form that accepts these fields and no others.
func only(list ...Field) Rules { return Rules{List: list} }

// sent is a post without files: a name, a value, and so on, in the order they were sent.
func sent(pairs ...string) Posted {
	p := Posted{Values: url.Values{}}
	for i := 0; i < len(pairs); i += 2 {
		p.Values.Add(pairs[i], pairs[i+1])
	}
	return p
}

// withFile adds a chosen file to a post, as whoever reads the post gives it.
func (p Posted) withFile(field, name string) Posted {
	p.Values.Add(field, name+" (file not kept)")
	p.Files = map[string]string{field: name}
	return p
}

type values = map[string]string

func TestOnlyTheChosenFieldsAreKept(t *testing.T) { // ACT-AC24, ACT-R12
	t.Parallel()
	list := only(Field{"name", Text, true}, Field{"email", Email, false}, Field{"message", Long, false})
	for what, tt := range map[string]struct {
		rules Rules
		sent  Posted
		kept  values
	}{
		"others among them":            {list, sent("name", "Ada", "company", "Boxworks", "email", "ada@b.example", "site", "https://else.example"), values{"name": "Ada", "email": "ada@b.example"}},
		"in other capitals":            {list, sent("NAME", "Ada", "Email", "ada@b.example"), values{"name": "Ada", "email": "ada@b.example"}},
		"with blanks around":           {list, sent(" name\t", "Ada", "\u00a0message ", "hello"), values{"name": "Ada", "message": "hello"}},
		"spelled by the owner":         {only(Field{"Full Name", Text, true}), sent("full name", "Ada"), values{"Full Name": "Ada"}},
		"other capitals of ö":          {only(Field{"Größe", Text, true}), sent("GRÖßE", "3"), values{"Größe": "3"}},
		"the same to look at":          {only(Field{"Gr\u00f6\u00dfe", Text, false}), sent("Gro\u0308\u00dfe", "3"), values{}},
		"a name with brackets":         {only(Field{"interests[]", Text, true}), sent("interests[]", "boxes"), values{"interests[]": "boxes"}},
		"not without the brackets":     {only(Field{"interests[]", Text, false}), sent("interests", "boxes"), values{}},
		"names of a language":          {only(Field{"__proto__", Text, true}, Field{"<b>", Text, true}, Field{"How many", Number, true}), sent("__proto__", "a", "<b>", "b", "How many", "3"), values{"__proto__": "a", "<b>": "b", "How many": "3"}},
		"twice, empty first":           {list, sent("name", "", "name", "Ada"), values{"name": "Ada"}},
		"sent twice":                   {list, sent("name", "Ada", "name", "Eve"), values{"name": "Ada, Eve"}},
		"others in two spellings":      {list, sent("name", "Ada", "Phone", "1", "phone", "2"), values{"name": "Ada"}},
		"an optional one is empty":     {list, sent("name", "Ada", "message", ""), values{"name": "Ada", "message": ""}},
		"only others":                  {only(Field{"name", Text, false}), sent("company", "Boxworks"), values{}},
		"as it was typed":              {only(Field{"n", Number, true}, Field{"e", Email, true}, Field{"t", Text, true}, Field{"l", Long, true}), sent("n", " +1,5 ", "e", " Ada <ada@b.example> ", "t", " hello ", "l", " a\r\nb "), values{"n": " +1,5 ", "e": " Ada <ada@b.example> ", "t": " hello ", "l": " a\r\nb "}},
		"nothing was ever chosen":      {Rules{}, sent("name", "Ada"), values{}},
		"any":                          {Rules{Any: true}, sent("name", "Ada", "Name", "Eve", " x ", "1", "name", "Ida"), values{"name": "Ada, Ida", "Name": "Eve", " x ": "1"}},
		"any, with a list from before": {Rules{Any: true, List: []Field{{"phone", Number, true}}}, sent("name", "Ada", "Phone", "none"), values{"name": "Ada", "Phone": "none"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			kept, wrong := tt.rules.Judge(tt.sent)
			if len(wrong) > 0 || !maps.Equal(kept, tt.kept) {
				t.Errorf("ACT-AC24 kept is %q, refused for %v; want %q", kept, wrong, tt.kept)
			}
		})
	}
}

// TestWhatAKindTakes is one field of a kind, required, and what a visitor put into it.
func TestWhatAKindTakes(t *testing.T) { // ACT-AC25, design E27
	t.Parallel()
	for _, tt := range []struct {
		kind  Kind
		typed []string
		why   Why // "" when it is taken
	}{
		{Number, []string{"400", "-3", "+1,5", "0.5", "0", "007", " 400 ", "-0,25"}, ""},
		{Number, []string{"1e5", "1 000", "1,000.50", "-", "+", "+49 30 1", "1.2.3", "1,2,3", "--3", "3-", "0x10", "NaN", "Inf", "400 pieces", "4\n5", ".", ",", "ada"}, NotNumber},
		{Text, []string{"hello", "400", "ada@b.example", "hello\n", "hello\r\n", "hello\r\n\r\n", "\nhello"}, ""},
		{Text, []string{"a\nb", "a\r\nb", "a\rb", "a\n\nb\n"}, NotOneLine},
		{Long, []string{"hello", "a\nb", "a\r\n\r\nb\r\n", strings.Repeat("long ", 10_000)}, ""},
		{Email, []string{"ada@b.example", "Ada <ada@b.example>", "ada@localhost", " ada@b.example ", "ADA@B.EXAMPLE"}, ""},
		{Email, []string{"ada", "ada@", "@b.example", "ada@b.example, eve@b.example", "john doe@b.example", "ada@b.example\neve@b.example", "400"}, NotEmail},
		{Text, []string{"", " ", "\t\r\n", "\u00a0\u3000", "\ufeff"}, Missing},
		{Long, []string{"", " \n "}, Missing},
		{Email, []string{"", "  "}, Missing},
		{Number, []string{"", "  "}, Missing},
	} {
		for _, typed := range tt.typed {
			for _, required := range []bool{true, false} {
				why, gives := tt.why, values{"it": typed}
				if why == Missing && !required {
					why = "" // an optional field may be left empty, whatever its kind
				}
				kept, wrong := only(Field{"it", tt.kind, required}).Judge(sent("it", typed))
				where := fmt.Sprintf("ACT-AC25 %q in a field of the kind %s, required: %v", typed, tt.kind, required)
				if why != "" {
					if !slices.Equal(wrong, []Problem{{"it", why}}) {
						t.Errorf("%s: refused for %q, want %q", where, wrong, why)
					}
				} else if len(wrong) > 0 || !maps.Equal(kept, gives) {
					t.Errorf("%s: kept is %q, refused for %q; want it taken as it is", where, kept, wrong)
				}
			}
		}
	}
}

func TestEveryReasonIsGivenAtOnceInTheOwnersOrder(t *testing.T) { // ACT-AC25, design E26, E45
	t.Parallel()
	list := only(Field{"Quantity", Number, false}, Field{"name", Text, true}, Field{"Email", Email, true}, Field{"about", Long, true}, Field{"city", Text, false})
	for what, tt := range map[string]struct {
		sent  Posted
		wrong []Problem
	}{
		"two missing and one of a wrong kind": {sent("quantity", "many", "about", " ", "email", "ada@b.example"),
			[]Problem{{"Quantity", NotNumber}, {"name", Missing}, {"about", Missing}}},
		"nothing sent": {sent(), []Problem{{"name", Missing}, {"Email", Missing}, {"about", Missing}}},
		"only others":  {sent("company", "Boxworks"), []Problem{{"name", Missing}, {"Email", Missing}, {"about", Missing}}},
		"one in two spellings": {sent("name", "Ada", "email", "ada@b.example", "Email", "eve@b.example", "about", "hello"),
			[]Problem{{"Email", SentTwice}}},
		"in two that say the same": {sent("name", "Ada", "NAME", "Ada", "email", "ada@b.example", "about", "hello"), []Problem{{"name", SentTwice}}},
		"in two, one with blanks":  {sent("name", "Ada", " name", "Eve", "email", "ada@b.example", "about", "hello"), []Problem{{"name", SentTwice}}},
		"in two, one empty":        {sent("name", "Ada", "Name", "", "email", "ada@b.example", "about", "hello"), []Problem{{"name", SentTwice}}},
		"an optional one in two":   {sent("name", "Ada", "city", "", "City", "", "email", "ada@b.example", "about", "hello"), []Problem{{"city", SentTwice}}},
		"twice, both empty":        {sent("name", "", "name", " ", "email", "ada@b.example", "about", "hello"), []Problem{{"name", Missing}}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			if _, wrong := list.Judge(tt.sent); !slices.Equal(wrong, tt.wrong) {
				t.Errorf("ACT-AC25 refused for %q, want %q", wrong, tt.wrong)
			}
		})
	}
}

// TestAFieldNamedEmailHoldsAnAddressWhateverItsKind: it is who wrote, and what is no address there
// was refused before, without a word about which field.
func TestAFieldNamedEmailHoldsAnAddressWhateverItsKind(t *testing.T) { // ACT-AC25 (default)
	t.Parallel()
	for _, name := range []string{"email", "Email", "EMAIL"} {
		for _, kind := range []Kind{Text, Long} {
			list := only(Field{name, kind, false}, Field{"message", Long, false})
			for typed, why := range map[string]Why{"ada@b.example": "", "": "", "ada": NotEmail, "none, thanks": NotEmail} {
				_, wrong := list.Judge(sent("email", typed, "message", "hello"))
				var want []Problem
				if why != "" {
					want = []Problem{{name, why}}
				}
				if !slices.Equal(wrong, want) {
					t.Errorf("ACT-AC25 %q in the field %s of the kind %s: refused for %q, want %q", typed, name, kind, wrong, want)
				}
			}
		}
	}
}

// TestAFileInAChosenField: its name may be an address or a number, and stays the name of a file.
func TestAFileInAChosenField(t *testing.T) { // ACT-AC25 (default)
	t.Parallel()
	for _, tt := range []struct {
		field Field
		file  string
		why   Why
	}{
		{Field{"cv", Text, true}, "cv.pdf", ""},
		{Field{"cv", Long, true}, "cv.pdf", ""},
		{Field{"cv", Email, true}, "ada@b.example", NotEmail}, // "(file not kept)" is a comment to who reads an address
		{Field{"cv", Email, false}, "cv.pdf", NotEmail},
		{Field{"cv", Number, false}, "400", NotNumber},
		{Field{"email", Text, false}, "ada@b.example", NotEmail},
	} {
		kept, wrong := only(tt.field).Judge(sent().withFile(tt.field.Name, tt.file))
		if tt.why != "" {
			if !slices.Equal(wrong, []Problem{{tt.field.Name, tt.why}}) {
				t.Errorf("ACT-AC25 the file %q in %+v: refused for %q, want %q", tt.file, tt.field, wrong, tt.why)
			}
		} else if want := (values{"cv": tt.file + " (file not kept)"}); len(wrong) > 0 || !maps.Equal(kept, want) {
			t.Errorf("ACT-AC25 the file %q in %+v: kept is %q, refused for %q; want %q", tt.file, tt.field, kept, wrong, want)
		}
	}
	if _, wrong := only(Field{"cv", Text, true}).Judge(sent("cv", "mine").withFile("photo", "me.png")); len(wrong) > 0 {
		t.Errorf("ACT-AC25 a file in another field: refused for %q", wrong)
	}
}

// keeps says whether value is what is kept of a field that was sent with these values (TAG-R14, design
// E23), worked out one by one. Of an address it is the first that is filled in; one that is wrong behind
// an empty one refused nothing before, and is not kept.
func keeps(f Field, value string, sent []string) bool {
	if f.Kind == Email || f.Name == "email" {
		at := slices.IndexFunc(sent, func(one string) bool { return !sender.Blank(one) })
		if at < 0 || at > 0 && !f.Required && sent[at] != "ada@b.example" { // the only address that is sent here
			return sender.Blank(value)
		}
		return value == sent[at]
	}
	var want []string
	for _, one := range sent {
		if !sender.Blank(one) && !slices.Contains(want, one) {
			want = append(want, one)
		}
	}
	if want == nil && len(sent) > 1 {
		return sender.Blank(value)
	}
	if want == nil {
		return value == sent[0]
	}
	return value == strings.Join(want, ", ")
}

// TestAMessageIsWholeOrRefused is what holds for any rules and any post: either every chosen field
// is as its rule says and nothing else is there, or each reason names a field of the list, once and
// in its order, and says nothing that was sent.
func TestAMessageIsWholeOrRefused(t *testing.T) { // ACT-AC24, ACT-AC25
	t.Parallel()
	random := rand.New(rand.NewPCG(38, 12))
	names := []string{"name", "Name", " name ", "email", "E-Mail", "quantity", "Größe", "GRÖßE", "Gro\u0308ße", "__proto__", "<b>", "interests[]", "", " ", "zz\nname"}
	typed := []string{"", " ", "Ada", "ada@b.example", "ada@b.example, eve@b.example", "400", "1e5", "a\nb", "zz-typed", "a\n"}
	kinds := []Kind{Text, Email, Number, Long}
	folded := func(name string) string { return strings.ToLower(sender.TrimBlank(name)) }
	taken, refused := 0, 0
	for range 20_000 {
		var list []Field
		for range random.IntN(5) {
			name := names[random.IntN(len(names)-3)]
			if !slices.ContainsFunc(list, func(f Field) bool { return folded(f.Name) == folded(name) }) {
				list = append(list, Field{name, kinds[random.IntN(len(kinds))], random.IntN(2) == 0})
			}
		}
		post := Posted{Values: url.Values{}}
		for range random.IntN(7) {
			post.Values.Add(names[random.IntN(len(names))], typed[random.IntN(len(typed))])
		}
		kept, wrong := only(list...).Judge(post)
		where := fmt.Sprintf("%+v of %q", list, post.Values)
		if len(wrong) > 0 {
			refused++
			at := -1
			for _, p := range wrong {
				is := slices.IndexFunc(list, func(f Field) bool { return f.Name == p.Name })
				if is <= at || p.Why == "" || strings.Contains(string(p.Why), "zz-typed") {
					t.Fatalf("ACT-AC25 %s: refused for %q", where, wrong)
				}
				at = is
			}
			continue
		}
		taken++
		for name := range kept {
			if !slices.ContainsFunc(list, func(f Field) bool { return f.Name == name }) {
				t.Fatalf("ACT-AC24 %s: %q is kept, and was not chosen", where, name)
			}
		}
		for _, f := range list {
			var spelled []string
			for name := range post.Values {
				if folded(name) == folded(f.Name) {
					spelled = append(spelled, name)
				}
			}
			value, has := kept[f.Name]
			switch {
			case len(spelled) > 1 && f.RefusesNothing(): // each is kept, see joined_test.go
				for _, name := range spelled {
					for _, one := range post.Values[name] {
						if !sender.Blank(one) && !strings.Contains(value, one) {
							t.Fatalf("ACT-AC24 %s: %q is kept as %q, without %q", where, f.Name, value, one)
						}
					}
				}
			case len(spelled) > 1:
				t.Fatalf("ACT-AC25 %s: %q came in two spellings, and one was picked", where, f.Name)
			case has != (len(spelled) == 1), has && !keeps(f, value, post.Values[spelled[0]]):
				t.Fatalf("ACT-AC24 %s: %q is kept as %q", where, f.Name, value)
			case f.Required && sender.Blank(value):
				t.Fatalf("ACT-AC25 %s: %q is needed, and was not there", where, f.Name)
			}
		}
	}
	if taken < 1000 || refused < 1000 {
		t.Errorf("%d are taken and %d refused, so this tests little", taken, refused)
	}
}

func TestALabelReadsAsWords(t *testing.T) { // ACT-D13, ACT-AC25
	t.Parallel()
	for name, want := range map[string]string{"email": "Email", "full_name": "Full name", "How many": "How many", "größe": "Größe", "übergröße_in_cm": "Übergröße in cm",
		"CEO": "CEO", "interests[]": "Interests[]", "<b>": "<b>", "2nd_name": "2nd name", "имя": "Имя", "名前": "名前"} {
		if got := Label(name); got != want {
			t.Errorf("ACT-D13 the field %q is called %q, want %q", name, got, want)
		}
	}
	for _, name := range []string{"_", "___", "__proto__", " _ "} { // nobody can read a label of blanks
		if got := Label(name); sender.Blank(got) {
			t.Errorf("ACT-D13 the field %q is called %q", name, got)
		}
	}
}

// TestTheFilesAreThoseOfTheKeptFields, by the owner's names: the check of who wrote reads them.
func TestTheFilesAreThoseOfTheKeptFields(t *testing.T) { // ACT-AC24
	t.Parallel()
	post := sent("note", "x", " CV ", "cv.pdf (file not kept)", "email", "me@b.example (file not kept)")
	post.Files = map[string]string{" CV ": "cv.pdf", "email": "me@b.example"}
	if got := only(Field{"Cv", Text, false}).Files(post); !maps.Equal(got, values{"Cv": "cv.pdf"}) {
		t.Errorf("ACT-AC24 the files of the chosen fields are %q", got)
	}
	if got := (Rules{Any: true}).Files(post); !maps.Equal(got, post.Files) {
		t.Errorf("ACT-R12 where any field is accepted the files are %q", got)
	}
}

func TestTheListOfKindsIsWhole(t *testing.T) { // ACT-R12
	t.Parallel()
	declared := slices.Sorted(maps.Values(astcheck.Constants(t, ".", "Kind")))
	var listed []string
	for _, k := range Kinds {
		listed = append(listed, string(k))
	}
	slices.Sort(listed)
	if !slices.Equal(declared, listed) {
		t.Errorf("ACT-R12 Kinds has %q, and the package declares %q", listed, declared)
	}
}

// TestAKindThatThereIsNoneOfTakesNothing.
func TestAKindThatThereIsNoneOfTakesNothing(t *testing.T) { // ACT-R12, design E46
	t.Parallel()
	if _, wrong := only(Field{"it", "zz", false}).Judge(sent("it", "x")); len(wrong) != 1 {
		t.Errorf("ACT-R12 a field of no kind is refused for %q", wrong)
	}
}
