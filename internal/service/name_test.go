package service_test

import (
	"errors"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/service"
)

// The name of an organization is typed by anybody and carried by our emails (ORG-D17): what
// it may be is said here, for making one and for renaming it.

const (
	familyOfFour = "\U0001F468\u200d\U0001F469\u200d\U0001F467\u200d\U0001F466" // one sign for whoever reads it
	eAcute       = "e\u0301"                                                    // a letter with its mark
)

// names is what is typed, what is kept of it, and why it is refused.
var names = map[string]struct {
	typed, kept string
	is          error
}{
	"a plain one":                         {"Boxworks", "Boxworks", nil},
	"one letter":                          {"B", "B", nil},
	"blanks at its ends":                  {" \t Box  works \u00a0\ufeff", "Box  works", nil},
	"a line break at its end":             {"Boxworks\r\n", "Boxworks", nil},
	"HTML code, as it was typed":          {`<b>Box</b> & "Sons"`, `<b>Box</b> & "Sons"`, nil},
	"right to left":                       {"\u05e2\u05e5 \u05d5\u05d1\u05e8\u05d6\u05dc 3", "\u05e2\u05e5 \u05d5\u05d1\u05e8\u05d6\u05dc 3", nil},
	"Persian, with its joiner":            {"\u06a9\u062a\u0627\u0628\u200c\u0641\u0631\u0648\u0634\u06cc", "\u06a9\u062a\u0627\u0628\u200c\u0641\u0631\u0648\u0634\u06cc", nil},
	"an emoji of several parts":           {"Box " + familyOfFour, "Box " + familyOfFour, nil},
	"60 letters":                          {strings.Repeat("a", 60), strings.Repeat("a", 60), nil},
	"60 letters and blanks at the ends":   {"  " + strings.Repeat("ß", 60) + "  ", strings.Repeat("ß", 60), nil},
	"60 letters, each with its mark":      {strings.Repeat(eAcute, 60), strings.Repeat(eAcute, 60), nil},
	"a title before a name":               {"Dr. Smith", "Dr. Smith", nil},
	"a saint":                             {"St. Mary's", "St. Mary's", nil},
	"initials":                            {"A.B. Tools", "A.B. Tools", nil},
	"three initials":                      {"J.R.R. Tolk & Co.", "J.R.R. Tolk & Co.", nil},
	"a number":                            {"No. 5", "No. 5", nil},
	"a number with a dot in it":           {"Studio 2.5", "Studio 2.5", nil},
	"dots that end it":                    {"And so on...", "And so on...", nil},
	"an @ that stands alone":              {"Tools @ Home", "Tools @ Home", nil},
	"a colon and a slash":                 {"Box: this/that", "Box: this/that", nil},
	"nothing":                             {"", "", service.ErrNoName},
	"blanks":                              {" \t\u00a0\u3000\n", "", service.ErrNoName},
	"61 letters":                          {strings.Repeat("a", 61), "", service.ErrLongName},
	"61 letters, each with its mark":      {strings.Repeat(eAcute, 61), "", service.ErrLongName},
	"200 letters":                         {strings.Repeat("a", 200), "", service.ErrLongName},
	"a line break":                        {"Box\nworks", "", service.ErrNameIsHidden},
	"a line break of an email's head":     {"Box\r\nBcc: eve", "", service.ErrNameIsHidden},
	"a line separator":                    {"Box\u2028works", "", service.ErrNameIsHidden},
	"a paragraph separator":               {"Box\u2029works", "", service.ErrNameIsHidden},
	"a next line":                         {"Box\u0085works", "", service.ErrNameIsHidden},
	"a tab":                               {"Box\tworks", "", service.ErrNameIsHidden},
	"a zero":                              {"Box\x00works", "", service.ErrNameIsHidden},
	"any quotes, which an email replaces": {"„Box‟ \"works\" ＂a＂ «b» ❝c❞ 〝d〞〟 “e”", "„Box‟ \"works\" ＂a＂ «b» ❝c❞ 〝d〞〟 “e”", nil},
	"an escape":                           {"Box\x1b[31mworks", "", service.ErrNameIsHidden},
	"a sign that turns what follows":      {"Box\u202eworks", "", service.ErrNameIsHidden},
	"a sign that ends such a one":         {"Box\u2069works", "", service.ErrNameIsHidden},
	"a mark of a direction":               {"Box\u200fworks", "", service.ErrNameIsHidden},
	"an Arabic mark of a direction":       {"Box\u061cworks", "", service.ErrNameIsHidden},
	"a scheme":                            {"http://box", "", service.ErrNameIsALink},
	"any scheme":                          {"See ftp://box now", "", service.ErrNameIsALink},
	"www.":                                {"www.box", "", service.ErrNameIsALink},
	"WWW. in capitals":                    {"At WWW.Box", "", service.ErrNameIsALink},
	"a domain":                            {"evil.example", "", service.ErrNameIsALink},
	"a domain in capitals":                {"EVIL.EXAMPLE", "", service.ErrNameIsALink},
	"a domain in a sentence":              {"Log in at evil.example now", "", service.ErrNameIsALink},
	"a domain with a path":                {"evil.example/x", "", service.ErrNameIsALink},
	"a domain with a port":                {"evil.example:80", "", service.ErrNameIsALink},
	"a domain below another":              {"a.b.example", "", service.ErrNameIsALink},
	"a domain of two letters":             {"box.co", "", service.ErrNameIsALink},
	"a domain that begins with a digit":   {"42.example", "", service.ErrNameIsALink},
	"a domain in brackets":                {"(evil.example)", "", service.ErrNameIsALink},
	"a domain before a comma":             {"evil.example, now", "", service.ErrNameIsALink},
	"a domain before a dot":               {"See evil.example.", "", service.ErrNameIsALink},
	"a domain in other letters":           {"b\u00f6se.beispiel", "", service.ErrNameIsALink},
	"a domain after a title that is fine": {"Dr. Smith evil.example", "", service.ErrNameIsALink},
	"an email address":                    {"eve@evil", "", service.ErrNameIsALink},
	"an email address with a domain":      {"Write to eve@evil.example", "", service.ErrNameIsALink},
}

func TestWhatAnOrganizationCanBeCalled(t *testing.T) { // ORG-AC8, ORG-D17
	t.Parallel()
	for what, tc := range names {
		got, err := service.ReadName(tc.typed)
		is(t, "ORG-AC8 "+what, err, tc.is)
		if got != tc.kept {
			t.Errorf("ORG-AC8 %s: %q is kept as %q, want %q", what, tc.typed, got, tc.kept)
		}
	}
	// Why these are refused is for the code to say; that they are is not.
	for what, typed := range map[string]string{
		"a domain with a joiner in it":      "evil.e\u200dxample",
		"a domain with a zero width space":  "evil.\u200bexample",
		"a domain with a soft hyphen":       "evil.ex\u00adample",
		"nothing but a sign that is hidden": "\u200b\u200d",
		"bytes that are no text":            "Box\xff\xfe",
		"a letter under ten thousand marks": "a" + strings.Repeat("\u0301", 10_000),
	} {
		if got, err := service.ReadName(typed); err == nil {
			t.Errorf("ORG-AC8 %s is a name: %.40q", what, got)
		}
	}
}

// TestNoNameIsALinkOrHidden puts names together from the pieces that make a link or turn a
// line, and asks of each one that is taken what our emails need of it.
func TestNoNameIsALinkOrHidden(t *testing.T) { // ORG-AC8, ORG-D17, ORG-AC32
	t.Parallel()
	seed := rand.Uint64()
	random := rand.New(rand.NewPCG(seed, 0))
	pieces := []string{"a", "evil", "Dr", "5", "\u00fc", "\u05e2", ".", ".", "example", "co", "/", ":", "://", "www", "@", " ", " ", ",", "(", "-", "\n", "\u202e", "\u200d", "\u0301", "\t", "&"}
	// With each letter goes its mark. "Dr.Dr5" is no link: a domain ends in letters.
	link := regexp.MustCompile(`(?i)://|(?:^|[^\pL\pN\pM])www\.|[\pL\pN]\pM*@[\pL\pN]|[\pL\pN]\pM*\.\pL\pM*(?:\pL\pM*)+(?:[^\pL\pN\pM]|$)`)
	taken := 0
	for range 20_000 {
		var typed strings.Builder
		for range 1 + random.IntN(8) {
			typed.WriteString(pieces[random.IntN(len(pieces))])
		}
		name, err := service.ReadName(typed.String())
		if err != nil {
			if !errors.Is(err, service.ErrNoName) && !errors.Is(err, service.ErrLongName) && !errors.Is(err, service.ErrNameIsALink) && !errors.Is(err, service.ErrNameIsHidden) {
				t.Fatalf("seed %d: ORG-AC8 %q is refused with %v, which no page can explain", seed, typed.String(), err)
			}
			continue
		}
		taken++
		switch again, err := service.ReadName(name); {
		case err != nil || again != name:
			t.Fatalf("seed %d: ORG-AC8 %q is kept as %q, and that is read as %q, %v", seed, typed.String(), name, again, err)
		case name == "" || name != strings.TrimSpace(name) || utf8.RuneCountInString(name) > utf8.RuneCountInString(typed.String()):
			t.Fatalf("seed %d: ORG-AC8 %q is kept as %q", seed, typed.String(), name)
		case link.MatchString(name):
			t.Fatalf("seed %d: ORG-D17 a mail program makes a link of %q", seed, name)
		case strings.ContainsFunc(name, func(r rune) bool {
			return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029'
		}):
			t.Fatalf("seed %d: ORG-AC8 %q has a sign that nobody sees", seed, name)
		}
	}
	if taken < 1000 {
		t.Errorf("only %d of 20000 were taken, so little was asked", taken)
	}
}

// TestANameIsJudgedByWhoeverKeepsIt: a page and a command alike, as one is made and as it
// gets another name.
func TestANameIsJudgedByWhoeverKeepsIt(t *testing.T) { // ORG-AC8, ORG-D17
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	id := w.organization("  Boxworks ", ada)
	called := func(want string) {
		t.Helper()
		o, err := w.Organization(id)
		w.must(err)
		same(t, "ORG-AC8 it is called", o.Name, want)
	}
	called("Boxworks")
	for what, tc := range names {
		if tc.is == nil {
			continue
		}
		is(t, "ORG-AC8 called anew: "+what, w.RenameOrganization(id, tc.typed), tc.is)
		_, err := w.CreateOrganization(tc.typed, omar.ID)
		is(t, "ORG-AC8 made: "+what, err, tc.is)
	}
	called("Boxworks")
	all, err := w.MembershipsOf(omar.ID)
	w.must(err)
	same(t, "ORG-AC8 what was made with such a name", len(all), 0)
	w.must(w.RenameOrganization(id, " Box & Sons \t"))
	called("Box & Sons")
	w.must(w.RenameOrganization(id, "Box & Sons")) // the same again
	called("Box & Sons")
}
