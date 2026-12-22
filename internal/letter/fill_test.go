package letter_test

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/letter"
)

// filledIn is one owner's text as the subject, the title and the body of an email
// to a person, made the way both waitlist emails are. All three say the same, but
// for the line breaks a subject can't have. owners is what is left of the owner's
// own words in the body.
func filledIn(t *testing.T, text string, p letter.Person) (said, owners string) {
	t.Helper()
	subject, l := letter.ForWaitlist("Workshop places", text, text, p)
	var all, own strings.Builder
	for _, s := range l.Body {
		all.WriteString(s.Text)
		if s.Own {
			own.WriteString(s.Text)
		}
	}
	for part, says := range map[string]string{"subject": subject, "title": l.Title} {
		if strings.Join(strings.Fields(says), " ") != strings.Join(strings.Fields(all.String()), " ") {
			t.Errorf("GRD-R21 the %s says %q, and the body %q", part, says, all.String())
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
		"no longer on the list": {"Hi {{name}}, #{{position}} ", letter.Person{Email: "ada@example.com"}, "Hi, # ", "Hi, # "},
		"a name that is one":    {"Hi {{name}}, {{email}}", letter.Person{Name: "{{email}}", Email: "ada@example.com", Position: 1}, "Hi {{email}}, ada@example.com", "Hi , "},
		"a name around a blank": {"{{name}}name}}", letter.Person{Name: "{{", Email: "ada@example.com", Position: 1}, "{{name}}", "name}}"},
		"text on many lines":    {"Hi {{name}},\n\n{{position}}\n", ada, "Hi Ada,\n\n42\n", "Hi ,\n\n\n"},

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
	const places = "https://boxworks.example/places"
	for _, text := range []string{places + " {{name}}", places + " {{name}}, soon", "{{name}} " + places, "See {{name}} " + places + "\n{{name}}"} {
		_, l := letter.ForWaitlist("Workshop places", "Hello", text, letter.Person{Email: "ada@example.com", Position: 1})
		e := render(t, l)
		if got := e.Page.Links(); len(got) != 1 || got[0] != places {
			t.Errorf("T10-S5 %q has the links %q, want %q", text, got, places)
		}
	}
}

const (
	greeting = "Hi {{name}}, see https://boxworks.example/places."
	greeted  = "Hi, see https://boxworks.example/places."
)

// T10-N1: a name with a web address in it is left out, as an empty one is.
func TestANameWithAWebAddressIsLeftOut(t *testing.T) {
	t.Parallel()
	names := []string{
		strings.Repeat("Ada ", 40) + "evil.example",    // after what would be shown
		strings.Repeat("a", 95) + " https://a.example", // where it would be cut
		"Ada\r\nevil.example",
	}
	// T10-D1: in any capitals, the common endings, and two letters after a part of
	// two letters or more.
	for _, ending := range []string{"com", "net", "org", "info", "biz", "io", "co", "app", "dev", "xyz", "online", "shop", "site", "top", "club", "me", "de", "uk"} {
		title := strings.ToUpper(ending[:1]) + ending[1:]
		names = append(names, "evil."+ending, "Evil."+title, "EVIL."+strings.ToUpper(ending), "Ada, see Evil."+title+"/x", "(Shop.Evil."+title+")", "Ada@Evil."+title+".")
	}
	for _, address := range []string{
		"https://evil.example/a", "http://evil", "HTTPS://Evil.Example", "ftp://evil", "x://y",
		"www.evil.example", "www.evil", "WWW.Evil.Example",
		"evil.example", "evil.com", "shop.evil.example", "evil-shop.co.uk", "münchen.example", "24.evil.example", "ada@evil.example",
	} {
		for _, around := range [][2]string{{"", ""}, {"Ada ", " now"}, {"(", ")"}, {"Ada, ", "."}, {"Ada:", "/x?y=1"}, {"“", "”!"}, {"אדה ", " שלום"}, {"<a href=\"", "\">x</a>"}} {
			names = append(names, around[0]+address+around[1])
		}
	}
	for _, name := range names {
		if said, _ := filledIn(t, greeting, letter.Person{Name: name, Email: "ada@example.com", Position: 1}); said != greeted {
			t.Errorf("T10-N1 with the name %q the email says %q, want %q", name, said, greeted)
		}
	}
}

// T10-N1, T10-D1: a dot alone makes no address, in any script, nor does a name that
// begins as a common ending does.
func TestANameWithADotIsKept(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"J.R.R. Tolkien", "J.R.R.Tolkien", "St. John", "Dr.Who", "Dr. Who", "J. Smith", "J.Smith", "St.John", "J.Wu", "J.Li Wu", "DR.WHO",
		"Dr.Cooper", "Dr.Melissa", "Dr.Ionescu", "Dr.Topol", "St.Clubb", "Dr.Dee", "Sammy Davis Jr.", "Ada B.", "Ph.D. Ada", "Ada...", "Ada. Bob.",
		"Yılmaz Ö.", "Ж. Иванов", "И.Иванов", "Γ. Παπαδόπουλος", "د. أحمد", "د.أحمد", "山田 太郎", "महेश कुमार", "김민준", "ד\"ר כהן",
		"O'Brien-Smith, Ada", "Ada: Bob / Eve", "wwwilma", "<b>Dora</b> & Co", "👩‍🚀 Ada", "http", "Ada @ Boxworks", "1. FC Köln",
	} {
		want := strings.ReplaceAll(greeting, "{{name}}", name)
		if said, _ := filledIn(t, greeting, letter.Person{Name: name, Email: "ada@example.com", Position: 1}); said != want {
			t.Errorf("T10-N1 with the name %q the email says %q, want %q", name, said, want)
		}
	}
}

// T10-N1: a name is one line of at most 100 characters, cut as a list cuts it.
func TestANameIsOneLineOfAHundredCharacters(t *testing.T) {
	t.Parallel()
	for typed, want := range map[string]string{
		strings.Repeat("ğ", 100):                strings.Repeat("ğ", 100),
		strings.Repeat("ğ", 100) + "\n":         strings.Repeat("ğ", 100),
		strings.Repeat("ğ", 101):                strings.Repeat("ğ", 100) + "…",
		strings.Repeat("w", 99) + "👩‍👩‍👧":       strings.Repeat("w", 99) + "…",
		strings.Repeat("Win a prize today ", 9): strings.TrimSpace(strings.Repeat("Win a prize today ", 5)) + " Win a priz…",
		"  Ada \r\n\r\n\t Lovelace\u2028":       "Ada Lovelace",
	} {
		if said, _ := filledIn(t, "Hi {{name}}!", letter.Person{Name: typed, Email: "ada@example.com", Position: 1}); said != "Hi "+want+"!" {
			t.Errorf("T10-N1 with the name %q the email says %q, want %q", typed, said, "Hi "+want+"!")
		}
	}
}
