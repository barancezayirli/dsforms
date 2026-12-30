package fields

import (
	"cmp"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/sender"
)

// A field that is sent several times keeps every value (T57 of phase 5; TAG-R14, design E23), and each
// is judged (E24). A field that holds an address is no row of boxes: its first value that is filled in
// counts, and the later ones do nothing, as before (TAG-R13; the lead's answer of 2026-12-29). How it is
// sent, and where it arrives, is in every_value_test.go of the program.

func TestEveryValueOfAFieldIsKept(t *testing.T) { // TAG-R14, E23
	t.Parallel()
	for what, tt := range map[string]struct {
		sent []string
		want string
	}{
		"three":                                    {[]string{"Design", "Hosting", "Support"}, "Design, Hosting, Support"},
		"in the order sent":                        {[]string{"c", "a", "b"}, "c, a, b"},
		"none":                                     {nil, ""},
		"one alone":                                {[]string{"Design"}, "Design"},
		"one alone, with blanks around it":         {[]string{" \tDesign\u00a0\r\n"}, " \tDesign\u00a0\r\n"},
		"one alone, of blanks":                     {[]string{" \t"}, " \t"},
		"one alone, empty":                         {[]string{""}, ""},
		"one alone, with commas":                   {[]string{", a,, a, "}, ", a,, a, "},
		"empty ones among them":                    {[]string{"", "Design", "", "", "Hosting", ""}, "Design, Hosting"},
		"ones of blanks among them":                {[]string{" ", "Design", "\t\u00a0", "\ufeff", "Hosting"}, "Design, Hosting"},
		"one that is filled in, with blanks":       {[]string{"", " Design ", ""}, " Design "},
		"all empty":                                {[]string{"", "", ""}, ""},
		"the same twice":                           {[]string{"Design", "Hosting", "Design", "Design"}, "Design, Hosting"},
		"only the same":                            {[]string{"Design", "Design"}, "Design"},
		"in other capitals, which is not the same": {[]string{"Design", "design"}, "Design, design"},
		"one with a comma":                         {[]string{"Design, print", "Hosting"}, "Design, print, Hosting"},
		"one that is a part of another":            {[]string{"a, b", "a", "b"}, "a, b, a, b"},
		"a hidden field before the box":            {[]string{"0", "1"}, "0, 1"},
		"lines, and other scripts":                 {[]string{"one\r\ntwo", "你好"}, "one\r\ntwo, 你好"},
	} {
		was := slices.Clone(tt.sent)
		if got := Joined(tt.sent); got != tt.want {
			t.Errorf("TAG-R14 %s: of %q is kept %q, want %q", what, tt.sent, got, tt.want)
		}
		if !slices.Equal(tt.sent, was) {
			t.Errorf("TAG-R14 %s: what was sent is %q after it, and was %q", what, tt.sent, was)
		}
	}
}

// TestNoValueIsLostAndNoneIsMadeUp holds for any list: what is kept are the values that were filled in,
// each once, where it stood first.
func TestNoValueIsLostAndNoneIsMadeUp(t *testing.T) { // TAG-R14, E23
	t.Parallel()
	const seed = 57
	r := rand.New(rand.NewPCG(seed, seed))
	each := []string{"", " ", "a", "A", "b", "ab", "a,b", "c d", "0", "1"} // none has the ", " that stands between two
	long := 0
	for n := range 20_000 {
		var values []string
		for range 1 + r.IntN(8) {
			values = append(values, each[r.IntN(len(each))])
		}
		got := Joined(values)
		if sender.Blank(strings.Join(values, "")) {
			if !sender.Blank(got) {
				t.Fatalf("TAG-R14 seed %d, try %d: of %q is kept %q", seed, n, values, got)
			}
			continue
		}
		last := -1
		kept := strings.Split(got, ", ")
		for _, one := range kept {
			at := slices.Index(values, one)
			if sender.Blank(one) || at <= last {
				t.Fatalf("TAG-R14 seed %d, try %d: of %q is kept %q, with %q where it does not belong", seed, n, values, got, one)
			}
			last = at
		}
		for _, one := range values {
			if !sender.Blank(one) && !slices.Contains(kept, one) {
				t.Fatalf("TAG-R14 seed %d, try %d: of %q is kept %q, without %q", seed, n, values, got, one)
			}
		}
		if len(kept) > 2 {
			long++
		}
	}
	if long < 5000 {
		t.Errorf("only %d lists have more than two values that count, so this shows little", long)
	}
}

// TestManyValuesCostNoMoreThanTheirNumber: 32 times as many take about 32 times as long, and not 1,000
// times. Each is measured on this computer beside the other, by its best of several tries, so that
// neither its speed nor what else it does counts.
func TestManyValuesCostNoMoreThanTheirNumber(t *testing.T) { // TAG-R14, E23
	t.Parallel()
	const few, times, far = 1000, 32, 250
	values := make([]string, few*times)
	for i := range values {
		values[i] = fmt.Sprintf("value %08d", i) // as long as each other, and all but the end the same
	}
	best := func(was time.Duration, values []string) time.Duration {
		began := time.Now()
		got := Joined(values)
		took := time.Since(began)
		if want := len(values)*len(values[0]) + (len(values)-1)*len(", "); len(got) != want {
			t.Fatalf("TAG-R14 of %d values %d letters are kept, want %d", len(values), len(got), want)
		}
		if was == 0 {
			return took
		}
		return min(was, took)
	}
	var one, all time.Duration
	for range 10 {
		for range 5 {
			one = best(one, values[:few])
		}
		all = best(all, values)
		if all < far*max(one, time.Microsecond) {
			return
		}
	}
	t.Errorf("TAG-R14 %d values take %v and %d take %v, which is more than %d times as long", few, one, len(values), all, far)
}

// TestOnlyWhatMayBeAnAddressIsLookedAtApart, and each once: every rule is asked about each, and an address
// has an "@". So many values without one, or one of them many times, cost no more than a few.
func TestOnlyWhatMayBeAnAddressIsLookedAtApart(t *testing.T) { // TAG-R14, E24
	t.Parallel()
	const many = 32_000
	const ada, eve = "ada@b.example", "Eve <eve@b.example>"
	numbers := slices.Repeat([]string{"1"}, many)
	different := make([]string, many)
	for i := range different {
		different[i] = fmt.Sprint("x", i)
	}
	for what, tt := range map[string]struct {
		sent url.Values
		want []string
	}{
		"the same number":                {url.Values{"a": numbers}, nil},
		"different ones":                 {url.Values{"a": different}, nil},
		"one address, many times":        {url.Values{"a": slices.Repeat([]string{ada}, many)}, []string{ada}},
		"two, many times":                {url.Values{"a": slices.Repeat([]string{ada, eve, "1"}, many/3)}, []string{ada, eve}},
		"one behind all the numbers":     {url.Values{"a": append(slices.Clone(numbers), eve)}, []string{eve}},
		"in two fields, one in both":     {url.Values{"a": {ada, "x"}, "b": {"", eve, ada}}, []string{ada, eve}},
		"one alone is looked at already": {url.Values{"a": {ada}, "b": {eve, "x"}}, []string{eve}},
		"the later ones of an address":   {url.Values{"email": {ada, eve}, "a": {"x", "y"}}, nil},
	} {
		for of, rules := range map[string]Rules{"any field": {Any: true}, "chosen ones": only(Field{"A", Text, false}, Field{"b", Long, false}, Field{"email", Text, false})} {
			got := rules.Apart(Posted{Values: tt.sent})
			slices.Sort(got)
			if want := slices.Sorted(slices.Values(tt.want)); !slices.Equal(got, want) {
				t.Errorf("TAG-R14 %s, in a form of %s: %d are looked at, %.80q; want %q", what, of, len(got), got, want)
			}
		}
	}
}

func TestOfAnAddressTheFirstThatIsFilledInIsKept(t *testing.T) { // TAG-R13, TAG-R14, E24
	t.Parallel()
	const ada, eve = "ada@b.example", "eve@b.example"
	for _, tt := range []struct {
		sent []string
		want string
	}{
		{nil, ""},
		{[]string{""}, ""},
		{[]string{"", " \t", "\ufeff"}, ""},
		{[]string{" \t"}, " \t"},
		{[]string{ada}, ada},
		{[]string{ada, eve}, ada},
		{[]string{eve, ada, ada}, eve},
		{[]string{"", " ", "\ufeff", ada, eve}, ada},
		{[]string{" Ada <" + ada + "> ", eve}, " Ada <" + ada + "> "},
		{[]string{"call me", ada}, "call me"}, // no later one stands in for it
	} {
		if got := First(tt.sent); got != tt.want {
			t.Errorf("TAG-R13 of %q is kept %q, want %q", tt.sent, got, tt.want)
		}
	}
}

// TestEachValueOfAChosenFieldIsJudgedByItsKind: one that is wrong refuses the message, wherever it stands,
// but for an address, of which the first that is filled in counts.
func TestEachValueOfAChosenFieldIsJudgedByItsKind(t *testing.T) { // TAG-R14, E24
	t.Parallel()
	const ada, eve = "ada@b.example", "eve@b.example"
	for _, tt := range []struct {
		name     string // "" is "it"
		kind     Kind
		sent     []string
		why      Why    // "" when it is taken
		kept     string // of what is taken
		optional bool
	}{
		{kind: Text, sent: []string{"Design", "Hosting", "Support"}, kept: "Design, Hosting, Support"},
		{kind: Text, sent: []string{"Design", "", "two\nlines"}, why: NotOneLine},
		{kind: Text, sent: []string{"two\r\nlines", "Design"}, why: NotOneLine},
		{kind: Long, sent: []string{"two\nlines", "Design"}, kept: "two\nlines, Design"},
		{kind: Number, sent: []string{"3", "4"}, kept: "3, 4"},
		{kind: Number, sent: []string{"1,5", " 2 "}, kept: "1,5,  2 "},
		{kind: Number, sent: []string{"3", "3"}, kept: "3"},
		{kind: Number, sent: []string{"", "3"}, kept: "3"},
		{kind: Number, sent: []string{"3", "many"}, why: NotNumber},
		{kind: Number, sent: []string{"many", "3"}, why: NotNumber},
		{kind: Number, sent: []string{"", "3", "4", "4 pieces"}, why: NotNumber},
		{kind: Number, sent: []string{"many", "more"}, why: NotNumber}, // said once
		{kind: Email, sent: []string{ada, ada}, kept: ada},
		{kind: Email, sent: []string{"", ada, " "}, kept: ada},
		// The first counts, and no later one refuses what was taken before.
		{kind: Email, sent: []string{ada, eve}, kept: ada},
		{kind: Email, sent: []string{" Ada <" + ada + "> ", eve}, kept: " Ada <" + ada + "> "},
		{kind: Email, sent: []string{ada, "call me", "", "a\nb"}, kept: ada},
		{kind: Email, sent: []string{"", " ", eve, ada}, kept: eve},
		{kind: Email, sent: []string{"call me", ada}, why: NotEmail},
		{kind: Email, sent: []string{"", "call me", ada}, why: NotEmail},
		{kind: Email, sent: []string{"", "call me"}, kept: "", optional: true}, // as before, when the empty one counted
		{name: "email", kind: Text, sent: []string{ada, eve, "call me"}, kept: ada},
		{name: "Email", kind: Long, sent: []string{"", ada, eve}, kept: ada, optional: true},
		{name: "email", kind: Text, sent: []string{"call me", ada}, why: NotEmail},
		// In a field of another kind and name they are a text like any other.
		{kind: Text, sent: []string{ada, eve}, kept: ada + ", " + eve},
		// Neither is an address, though they are one when they are joined.
		{kind: Email, sent: []string{`"Ada`, `Lind" <` + ada + ">"}, why: NotEmail},
		{kind: "zz", sent: []string{"", "x"}, why: ofNoKind},

		{kind: Text, sent: []string{"", " "}, why: Missing},
		{kind: Number, sent: []string{"", ""}, why: Missing},
		{kind: Text, sent: []string{"", ""}, kept: "", optional: true},
		{kind: Email, sent: []string{"", ""}, kept: "", optional: true},
		{kind: Number, sent: []string{"", "many"}, why: NotNumber, optional: true},
	} {
		name := cmp.Or(tt.name, "it")
		post := sent("other", "x")
		post.Values[strings.ToUpper(name)] = tt.sent
		kept, wrong := only(Field{name, tt.kind, !tt.optional}).Judge(post)
		where := fmt.Sprintf("TAG-R14 %q in the field %s of the kind %s", tt.sent, name, tt.kind)
		if tt.why != "" {
			if !slices.Equal(wrong, []Problem{{name, tt.why}}) || len(kept) > 0 {
				t.Errorf("%s: kept is %q, refused for %q, want %q", where, kept, wrong, tt.why)
			}
		} else if len(wrong) > 0 || !maps.Equal(kept, values{name: tt.kept}) {
			t.Errorf("%s: kept is %q, refused for %q; want %q", where, kept, wrong, tt.kept)
		}
	}
}

// TestAFileAmongTheValuesIsNoAddressAndNoNumber, whatever it is called. An address that was typed before a
// file counts, which only whoever reads the post can tell: that is in every_value_test.go of the program.
func TestAFileAmongTheValuesIsNoAddressAndNoNumber(t *testing.T) { // TAG-R14, E24, ACT-AC25
	t.Parallel()
	const file = " (file not kept)" // to who reads an address, a comment
	for _, tt := range []struct {
		field Field
		typed string
		file  string
		why   Why
	}{
		{Field{"it", Text, true}, "mine", "cv.pdf", ""},
		{Field{"it", Long, true}, "mine", "cv.pdf", ""},
		{Field{"it", Email, true}, "ada@b.example", "ada@b.example", NotEmail},
		{Field{"it", Email, false}, "", "ada@b.example", NotEmail},
		{Field{"email", Long, true}, "ada@b.example", "ada@b.example", NotEmail},
		{Field{"it", Number, true}, "400", "400", NotNumber},
		{Field{"email", Text, false}, "", "ada@b.example", NotEmail},
	} {
		first := sent(tt.field.Name, tt.typed).withFile(tt.field.Name, tt.file)
		last := sent().withFile(tt.field.Name, tt.file)
		last.Values.Add(tt.field.Name, tt.typed)
		posts := map[string]Posted{tt.file + file + ", " + tt.typed: last}
		if tt.why != NotEmail {
			posts[tt.typed+", "+tt.file+file] = first
		}
		for want, post := range posts {
			kept, wrong := only(tt.field).Judge(post)
			if tt.why != "" {
				if !slices.Equal(wrong, []Problem{{tt.field.Name, tt.why}}) {
					t.Errorf("TAG-R14 %q in %+v: refused for %q, want %q", post.Values, tt.field, wrong, tt.why)
				}
			} else if len(wrong) > 0 || !maps.Equal(kept, values{"it": want}) {
				t.Errorf("TAG-R14 %q in %+v: kept is %q, refused for %q; want %q", post.Values, tt.field, kept, wrong, want)
			}
		}
	}
}

// TestAFieldThatRefusesNothingTakesEverySpelling: a form of long ago can post "Phone" and "phone", and was taken
// before the field was chosen. Every value is kept, in the order of the spellings, and is looked at as others are. A
// field that refuses anything still refuses two (ACT-AC24).
func TestAFieldThatRefusesNothingTakesEverySpelling(t *testing.T) { // TAG-AC11, E11, T58
	t.Parallel()
	for what, tt := range map[string]struct {
		sent Posted
		kept string
	}{
		"two":                      {sent("phone", "2", "Phone", "1"), "1, 2"},
		"three, one with blanks":   {sent(" phone", "0", "PHONE", "1", "phone", "2"), "0, 1, 2"},
		"the same in both":         {sent("phone", "1", "Phone", "1"), "1"},
		"one empty":                {sent("phone", "2", "Phone", ""), "2"},
		"both empty":               {sent("phone", "", "Phone", " "), ""},
		"several under each":       {sent("phone", "3", "phone", "4", "Phone", "1", "Phone", "2"), "1, 2, 3, 4"},
		"lines, and two addresses": {sent("phone", "ada@b.example", "Phone", "a\nb"), "a\nb, ada@b.example"},
	} {
		for range 20 { // whatever order a map gives
			kept, wrong := only(Field{"phone", Long, false}).Judge(tt.sent)
			if value, has := kept["phone"]; len(wrong) > 0 || !has || value != tt.kept {
				t.Fatalf("E11 %s: kept is %q, refused for %q; want %q", what, kept, wrong, tt.kept)
			}
		}
		for _, f := range []Field{{"phone", Long, true}, {"phone", Text, false}, {"phone", Number, false}, {"phone", Email, false}} {
			if _, wrong := only(f).Judge(tt.sent); !slices.Equal(wrong, []Problem{{"phone", SentTwice}}) {
				t.Errorf("ACT-AC24 %s, in %+v: refused for %q", what, f, wrong)
			}
		}
	}

	list := only(Field{"phone", Long, false})
	if got := list.Apart(sent("phone", "ada@b.example", "Phone", "eve@b.example")); !slices.Equal(slices.Sorted(slices.Values(got)), []string{"ada@b.example", "eve@b.example"}) {
		t.Errorf("TAG-R14 of two spellings %q are looked at, want both", got)
	}
	// The filter reads the name of a file in the place of its field, so what is typed beside it must not be hidden.
	two := sent("phone", "x").withFile("Phone", "cv.pdf")
	if got := list.Files(two); len(got) > 0 {
		t.Errorf("ACT-AC24 with a typed value under the other spelling the files are %q, want none", got)
	}
	two = sent("Phone", "cv.pdf (file not kept)", "phone", "photo.png (file not kept)")
	two.Files = map[string]string{"Phone": "cv.pdf", "phone": "photo.png"}
	if got := list.Files(two); !maps.Equal(got, values{"phone": "cv.pdf, photo.png"}) {
		t.Errorf("ACT-AC24 the files of two spellings are %q, want both", got)
	}
	if got := only(Field{"phone", Text, false}).Files(two); len(got) > 0 {
		t.Errorf("ACT-AC24 a field that refuses two spellings has the files %q", got)
	}
}
