package letter_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/barancezayirli/formward/internal/letter"
)

// places is the waitlist's name.
const places = "Workshop places"

// filledIn is one owner's text as the subject, the title and the body of an email
// to a person, made the way both waitlist emails are. All three say the same, but
// for the line breaks a subject can't have, and for a text that comes to nothing:
// then the subject is the waitlist's name (T10-N6). owners is what is left of the
// owner's own words in the body.
func filledIn(t testing.TB, text string, p letter.Person) (said, owners string) {
	t.Helper()
	subject, l := letter.ForWaitlist(places, text, text, p)
	var all, own strings.Builder
	for _, s := range l.Body {
		all.WriteString(s.Text)
		if s.Own {
			own.WriteString(s.Text)
		}
	}
	want := strings.Join(strings.Fields(all.String()), " ")
	if want == "" {
		want = places
	}
	for part, says := range map[string]string{"subject": subject, "title": l.Title} {
		if strings.Join(strings.Fields(says), " ") != want {
			t.Errorf("GRD-R21, T10-N6 the %s says %q, and the body %q", part, says, all.String())
		}
	}
	return all.String(), own.String()
}

// GRD-R21, T10-S5: a name that is empty takes the blank before it along, and
// nothing else changes.
func TestAPersonIsPutIntoTheOwnersText(t *testing.T) {
	t.Parallel()
	ada := letter.Person{Name: "Ada", Email: "ada@example.com", Position: 42}
	nobody := letter.Person{Email: "ada@example.com", Position: 1}
	far := letter.Person{Name: "Ada", Email: "ada@example.com", Position: 4812}
	for name, tc := range map[string]struct {
		text   string
		person letter.Person
		want   string
		owners string // what is left of the owner's own words
	}{
		"the name":            {"Hi {{name}}", ada, "Hi Ada", "Hi "},
		"the email and place": {"{{email}} is #{{position}}", ada, "ada@example.com is #42", " is #"},
		"a place past 999":    {"#{{position}}", far, "#4,812", "#"}, // U3
		// C1: an address leads where it did, and the words around it have the comma.
		"a place at the end of an address": {"See https://boxworks.example/?place={{position}}", far, "See https://boxworks.example/?place=4812", "See https://boxworks.example/?place="},
		"a place inside an address":        {"(https://boxworks.example/{{position}}/me).", far, "(https://boxworks.example/4812/me).", "(https://boxworks.example//me)."},
		"a place right after an address":   {"https://boxworks.example/in {{position}}", far, "https://boxworks.example/in 4,812", "https://boxworks.example/in "},
		"a place on the line after one":    {"https://boxworks.example/in\n{{position}}", far, "https://boxworks.example/in\n4,812", "https://boxworks.example/in\n"},
		"a place in words and an address":  {"Number {{position}}: http://boxworks.example/{{position}}, not {{position}}", far, "Number 4,812: http://boxworks.example/4812, not 4,812", "Number : http://boxworks.example/, not "},
		"an address with two blanks":       {"https://boxworks.example/?who={{email}}&place={{position}}", far, "https://boxworks.example/?who=ada@example.com&place=4812", "https://boxworks.example/?who=&place="},
		"nothing to fill in":               {"no blanks here", ada, "no blanks here", "no blanks here"},
		"no text":                          {"", ada, "", ""},
		"a blank nobody knows":             {"{{unknown}} stays", ada, "{{unknown}} stays", "{{unknown}} stays"},
		"the same one twice":               {"{{name}} and {{name}}", ada, "Ada and Ada", " and "},
		"one after the other":              {"{{name}}{{position}}", ada, "Ada42", ""},
		"no longer on the list":            {"Hi {{name}}, #{{position}} ", letter.Person{Email: "ada@example.com"}, "Hi, # ", "Hi, # "},
		"a name that is one":               {"Hi {{name}}, {{email}}", letter.Person{Name: "{{email}}", Email: "ada@example.com", Position: 1}, "Hi {{email}}, ada@example.com", "Hi , "},
		"a name around a blank":            {"{{name}}name}}", letter.Person{Name: "{{", Email: "ada@example.com", Position: 1}, "{{name}}", "name}}"},
		"text on many lines":               {"Hi {{name}},\n\n{{position}}\n", ada, "Hi Ada,\n\n42\n", "Hi ,\n\n\n"},

		"no name, and a sign":            {"Hi {{name}}!", nobody, "Hi!", "Hi!"},
		"no name, and a comma":           {"Hi {{name}},\n\nyou are number {{position}}.", nobody, "Hi,\n\nyou are number 1.", "Hi,\n\nyou are number ."},
		"no name at the end":             {"Welcome, {{name}}", nobody, "Welcome,", "Welcome,"},
		"no name in the middle":          {"Hi {{name}} and welcome", nobody, "Hi and welcome", "Hi and welcome"},
		"no name at the start":           {"{{name}}, welcome", nobody, ", welcome", ", welcome"},
		"no name twice":                  {"Hi {{name}} {{name}}, {{name}}", nobody, "Hi,", "Hi,"},
		"no name after a word":           {"Hi-{{name}}!", nobody, "Hi-!", "Hi-!"},
		"no name, after a blank of ours": {"{{email}} {{name}}!", nobody, "ada@example.com!", "!"},
		"no name at the start of a line": {"Hello\n\n{{name}}, welcome  back", nobody, "Hello\n\n, welcome  back", "Hello\n\n, welcome  back"},
		"no name, a fixed blank":         {"Hi\u00a0{{name}},", nobody, "Hi,", "Hi,"},
		"a name of blanks":               {"Hi {{name}},", letter.Person{Name: " \u00a0\r\n", Email: "ada@example.com", Position: 1}, "Hi,", "Hi,"},
		"no place keeps its blank":       {"Number {{position}}, {{name}}", letter.Person{Email: "ada@example.com", Name: "Ada"}, "Number , Ada", "Number , "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			said, owners := filledIn(t, tc.text, tc.person)
			if said != tc.want {
				t.Errorf("GRD-R21 it says %q, want %q", said, tc.want)
			}
			if owners != tc.owners {
				t.Errorf("GRD-D17 the owner's own words are %q, want %q", owners, tc.owners)
			}
		})
	}
}

// T10-S5, GRD-D17: an empty name beside the owner's address changes nothing about it.
func TestAnAddressBesideAnEmptyNameIsStillALink(t *testing.T) {
	t.Parallel()
	const address = "https://boxworks.example/places"
	for _, text := range []string{address + " {{name}}", address + " {{name}}, soon", "{{name}} " + address, "See {{name}} " + address + "\n{{name}}"} {
		_, l := letter.ForWaitlist(places, "Hello", text, letter.Person{Email: "ada@example.com", Position: 1})
		e := render(t, l)
		if got := e.Page.Links(); len(got) != 1 || got[0] != address {
			t.Errorf("T10-S5 %q has the links %q, want %q", text, got, address)
		}
	}
}

// T10-N6: a subject that comes to nothing is the waitlist's name.
func TestAnEmptySubjectIsTheNameOfTheWaitlist(t *testing.T) {
	t.Parallel()
	for _, subject := range []string{"{{name}}", " {{name}} ", "{{name}}{{name}}", "{{position}}", "\u00a0{{name}}\n", "", " "} {
		for _, name := range []string{"", " ", "evil.example"} {
			got, l := letter.ForWaitlist(places, subject, "Hello", letter.Person{Name: name, Email: "ada@example.com"})
			if got != places || l.Title != places {
				t.Errorf("T10-N6 for %q and the name %q the subject is %q and the title %q, want %q", subject, name, got, l.Title, places)
			}
		}
	}
	if got, _ := letter.ForWaitlist(places, "{{name}}!", "Hello", letter.Person{Email: "ada@example.com"}); got != "!" {
		t.Errorf("T10-N6 a subject with a sign in it is %q, want it as it is", got)
	}
}

// called is a person's name as an email says it, "" when it is left out.
func called(t testing.TB, typed string) string {
	t.Helper()
	said, _ := filledIn(t, "Hi {{name}}!", letter.Person{Name: typed, Email: "ada@example.com", Position: 1})
	name, begins := strings.CutPrefix(said, "Hi")
	name, ends := strings.CutSuffix(name, "!")
	if !begins || !ends || name != "" && name[0] != ' ' {
		t.Errorf("GRD-R21 with the name %q the email says %q", typed, said)
	}
	return strings.TrimPrefix(name, " ")
}

// leftOut are names that hold a web address or an email address.
func leftOut() (names []string) {
	names = []string{
		"Ada\r\nevil.example", "Ada @ Boxworks", "@", "Awww.Ada", "WWW.", "www. Ada", "WwW\u3002Ada", "www\u2024Ada", "www\ufe52Ada",
		"Ada 3.5", "Ada.4", "1.1.1.1", "\u0661.\u0662", "ada-.bob", "ada_.bob", "a.b", "A.b",
		strings.Repeat("a", 90) + " evil.example", // cut inside of it

		// a letter and its accent, typed as one character or as two
		"caf\u00e9.example", "cafe\u0301.example", "Rene\u0301.4",

		// what nobody sees is not there
		"evil.\u200bcom", "evil\u200b.com", "evil\u00ad.com", "evil.\u2060com", "evil.\u034fcom", "evil.\u202ecom", "evil.\u3164com",
		"evil\ufe0f.com", "evil.\ufe0fcom", "evil\U000e0063.com", "evil.\u200dcom", "evil\u200c.com", "evil\ufeff\u200b.\u00ad\u200dcom",
		"evil\u200b\uff0ecom", "http:\u200b//evil", "http\u200d://evil", "http:/\u200c/evil", "w\u200bww.Evil", "www\u2060.Evil",
	}
	for _, address := range []string{
		"https://evil.example/a", "http://evil", "HTTPS://Evil.Example", "ftp://evil", "x://y",
		"www.evil.example", "www.evil", "WWW.Evil.Example",
		"evil.example", "evil.com", "shop.evil.example", "evil-shop.co.uk", "münchen.example", "24.evil.example", "EVIL.com", "Evil.somethingNew",
		"evil\u3002com", "evil\uff0ecom", "evil\uff61com", "evil\u2024com", "evil\ufe52com",
		"ada@evil.example", "Ada@Evil.Com", "ada@evil",
	} {
		for _, around := range [][2]string{{"", ""}, {"Ada ", " now"}, {"(", ")"}, {"Ada, ", "."}, {"Ada:", "/x?y=1"}, {"“", "”!"}, {"אדה ", " שלום"}, {"<a href=\"", "\">x</a>"}} {
			names = append(names, around[0]+address+around[1])
		}
	}
	return names
}

// kept is how a name reads that is not left out.
var kept = map[string]string{
	// A dot gets a blank before any letter, digit, accent or symbol (T10-11, T10-F4).
	"Ph.D., Ada": "Ph. D., Ada", "Ada .5": "Ada . 5", "Ada.+1": "Ada. +1", "Ada.<b>": "Ada. <b>",
	"Ada\u2024Bob\ufe52Eve": "Ada\u2024 Bob\ufe52 Eve", "Ada.\u0301x": "Ada. \u0301x", "Ada.\u24d2\u24de\u24dc": "Ada. \u24d2\u24de\u24dc", "Ada.👩\u200d🚀": "Ada. 👩\u200d🚀",
	"J.R.R. Tolkien": "J. R. R. Tolkien", "J.R.R.Tolkien": "J. R. R. Tolkien", "Dr.Who": "Dr. Who", "DR.WHO": "DR. WHO", "St.John": "St. John",
	"J.Smith": "J. Smith", "Ph.D. Ada": "Ph. D. Ada", "Evil.Com": "Evil. Com", "EVIL.COM": "EVIL. COM", "Shop.Evil.Co.Uk/x": "Shop. Evil. Co. Uk/x",
	"И.Иванов": "И. Иванов", "د.أحمد": "د. أحمد", "田.太郎": "田. 太郎", "田。太郎": "田。 太郎", "Ada\uff0eBob\uff61Eve": "Ada\uff0e Bob\uff61 Eve",
	"(Ada).Bob": "(Ada). Bob", "(Ada).bob": "(Ada). bob", "Ada..Bob": "Ada.. Bob",
	strings.Repeat("J.", 50): strings.TrimSpace(strings.Repeat("J. ", 50)), // a hundred characters, before the blanks

	// What nobody sees goes.
	"A\u00adda\u200b": "Ada", "\u202eAda\u202c": "Ada", "\ufeffAda \u2060Bob": "Ada Bob", "Dr.\u200bWho": "Dr. Who", "Ada\u200d": "Ada", "Ada \u200d Bob": "Ada Bob",
	"\u200cAda": "Ada", "Ada\U000e0063\U000e006f\U000e006d": "Ada", "\u3164": "", "\u200b\u200d": "",
	strings.Repeat("\u200b", 100) + "Ada": "Ada",
}

// asTyped are names that don't change by a letter.
var asTyped = []string{
	"J. R. R. Tolkien", "St. John", "Dr. Who", "J. Smith", "Sammy Davis Jr.", "Ada B.", "Ada...", "Ada. Bob.", ".", "Ada (Jr.)", "J.-P. Sartre", "J._P.", "Ada B.!", "“Ada B.”", "Ada B.: Bob", "Ada B./Bob", "Ada B.…", "1. FC Köln",
	"Yılmaz Ö.", "Ж. Иванов", "Γ. Παπαδόπουλος", "د. أحمد", "山田 太郎", "महेश कुमार", "김민준", "ד\"ר כהן", "Rene\u0301",
	"O'Brien-Smith, Ada", "Ada: Bob / Eve", "wwwilma", "www", "<b>Dora</b> & Co", "http", "https:", "// Ada",
	// The two joiners belong to the word or the picture they stand in.
	"علی\u200cرضا", "ශ\u0dca\u200dර\u0dd3", "क\u094d\u200dष", "👩\u200d🚀 Ada", "👩🏽\u200d🚀", "👨\u200d👩\u200d👧 Eve",
	// So does what makes a picture of a sign, and a flag of its letters.
	"❤\ufe0f Ada", "❤\ufe0f\u200d🔥", "👩🏽\u200d⚕\ufe0f", "🏴\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007f Ada",
}

// T10-N5: a name with an address in it is left out, as an empty one is, whatever
// that address ends in.
func TestANameWithAWebAddressIsLeftOut(t *testing.T) {
	t.Parallel()
	for _, name := range leftOut() {
		if got := called(t, name); got != "" {
			t.Errorf("T10-N5 the name %q reads %q, want it left out", name, got)
		}
	}
}

// T10-N5: every other name is there, and only a dot with something right behind it changes it.
func TestANameWithADotIsKept(t *testing.T) {
	t.Parallel()
	for typed, want := range kept {
		if got := called(t, typed); got != want {
			t.Errorf("T10-N5 the name %q reads %q, want %q", typed, got, want)
		}
	}
	for _, name := range asTyped {
		if got := called(t, name); got != name {
			t.Errorf("T10-N5 the name %q reads %q, want it as it was typed", name, got)
		}
	}
}

// unseen says that nobody sees this character by itself.
func unseen(r rune) bool {
	return unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// without is s without the characters that drop is true for.
func without(s string, drop func(rune) bool) string {
	return strings.Map(func(r rune) rune {
		if drop(r) {
			return -1
		}
		return r
	}, s)
}

const dots = ".\u3002\uff0e\uff61\u2024\ufe52"

// dotAndSign is a dot with punctuation right behind it, which is no dot itself.
var dotAndSign = regexp.MustCompile(`[` + dots + `][^\PP` + dots + `]`)

// T10-N5: whatever is typed as a name, what is sent of it leads nowhere, and is
// what was typed. T10-11, T10-F4: no letter, digit, accent or symbol stands
// right behind a dot, and what else does still does.
func FuzzANameLeadsNowhere(f *testing.F) {
	for _, name := range slices.Concat(leftOut(), asTyped) {
		f.Add(name)
	}
	for typed := range kept {
		f.Add(typed)
	}
	f.Fuzz(func(t *testing.T, typed string) {
		typed = string([]rune(typed)) // a byte that is no text is a "\ufffd"
		sent := called(t, typed)
		seen := without(sent, func(r rune) bool { return unseen(r) || unicode.IsControl(r) })
		if strings.Contains(seen, "://") || strings.Contains(seen, "@") {
			t.Errorf("T10-N5 the name %q reads %q, with an address in it", typed, sent)
		}
		r := []rune(seen)
		for i := 0; i+1 < len(r); i++ {
			if strings.ContainsRune(dots, r[i]) && unicode.In(r[i+1], unicode.L, unicode.Nd, unicode.M, unicode.S) {
				t.Errorf("T10-11 the name %q reads %q, with something right behind a dot", typed, sent)
			}
		}
		if sent != strings.Join(strings.Fields(sent), " ") {
			t.Errorf("T10-N5 the name %q reads %q, which is not one line", typed, sent)
		}
		if sent == "" {
			return
		}
		gone := func(r rune) bool { return unseen(r) || unicode.IsSpace(r) }
		said, all := without(sent, gone), without(typed, gone)
		if start, cut := strings.CutSuffix(said, "…"); said != all && !(cut && strings.HasPrefix(all, start)) {
			t.Errorf("T10-N5 the name %q reads %q, which is something else", typed, sent)
		}
		clean := without(typed, func(r rune) bool { return unseen(r) || unicode.IsControl(r) && !unicode.IsSpace(r) })
		if n := len(dotAndSign.FindAllString(clean, -1)); !strings.HasSuffix(sent, "…") && len(dotAndSign.FindAllString(seen, -1)) != n {
			t.Errorf("T10-F4 the name %q reads %q, with a blank between a dot and a sign", typed, sent)
		}
		plain := typed == strings.Join(strings.Fields(typed), " ") && len([]rune(typed)) <= 100 &&
			!strings.ContainsAny(typed, dots) && !strings.ContainsFunc(typed, unseen)
		if plain && sent != typed {
			t.Errorf("T10-N5 the name %q reads %q, want it as it was typed", typed, sent)
		}
	})
}

// T10-N1: a name is one line of at most 100 characters, cut as a list cuts it.
// T10-N5: what nobody sees is not counted, and what is cut off is not looked at.
func TestANameIsOneLineOfAHundredCharacters(t *testing.T) {
	t.Parallel()
	for typed, want := range map[string]string{
		strings.Repeat("ğ", 100):                       strings.Repeat("ğ", 100),
		strings.Repeat("ğ", 100) + "\n":                strings.Repeat("ğ", 100),
		strings.Repeat("ğ", 101):                       strings.Repeat("ğ", 100) + "…",
		strings.Repeat("ğ", 100) + "\u200b\u00ad":      strings.Repeat("ğ", 100),
		strings.Repeat("\u200bğ", 100):                 strings.Repeat("ğ", 100),
		strings.Repeat("w", 99) + "👩‍👩‍👧":              strings.Repeat("w", 99) + "…",
		strings.Repeat("Win a prize today ", 9):        strings.TrimSpace(strings.Repeat("Win a prize today ", 5)) + " Win a priz…",
		"  Ada \r\n\r\n\t Lovelace\u2028":              "Ada Lovelace",
		strings.Repeat("Ada ", 40) + "evil.example":    strings.TrimSpace(strings.Repeat("Ada ", 25)) + "…",
		strings.Repeat("a", 95) + " https://a.example": strings.Repeat("a", 95) + " http…",
		strings.Repeat("a", 94) + " evil.example":      strings.Repeat("a", 94) + " evil.…",
	} {
		if got := called(t, typed); got != want {
			t.Errorf("T10-N1 the name %q reads %q, want %q", typed, got, want)
		}
	}
}
