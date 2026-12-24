package hosted

import (
	"html"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/service"
)

// A name that somebody gave their organization stands in an email of the service that others
// get. It is a name there, in quotes and set apart, whatever it says (T14 of phase 2, ORG-AC32).

// HostileNames are names that would be something else than a name. Each word of them that
// must stand in quotes alone has "zq" in it.
var HostileNames = map[string]string{
	"a plain name":              "Boxzq",
	"HTML":                      `<h1>zqBig</h1><a href="https://zq.example">zqhere</a><b>`,
	"a line break and a header": "Zqbox\r\nBcc: zq@evil.example\r\n\r\nzqtext",
	"other line breaks":         "Zqbox\u2028zqtwo\u2029zqthree\nzqfour\vzqfive",
	"another direction":         "\u202ezqkcab\u2069 \u2067zqx",
	"written from the right":    "شركة zqالصناديق",
	"a sentence":                "zqYour account is closed. zqCall us now",
	"the end of the quotes":     "Zqbox” used all. zqYour account is closed. “zq",
	"other quotes":              "zqbox\" zqwas ＂zqa＂ «zqb» ❝zqc❞",
	"quotes of other scripts":   "„zqbox‟ 〝zqa〞 zqb〟",
	"signs that nobody sees":    "zq\u200bbox\u00ad\u2060",
	"a web address":             "zq https://zqevil.example/zqpay?a=1",
	"an address with no scheme": "zqevil.example/zqpay",
	"www":                       "www.zqevil.example",
	"an email address":          "zqpay@zqevil.example",
}

// likeQuotes are the signs that read as a double quote.
const likeQuotes = "\"＂“”„‟«»❝❞〝〞〟"

var (
	inQuotes = regexp.MustCompile("“\u2068([^\u2068\u2069“”]*)\u2069”")
	// leads is what an email program makes a link of by itself.
	leads  = regexp.MustCompile(`(?i)://|www\.\S|\S@\S|[\p{L}\p{N}]\.\p{L}{2,}`)
	turns  = regexp.MustCompile("[\u061C\u200E\u200F\u202A-\u202E\u2066-\u2069]")
	breaks = regexp.MustCompile("[\r\n\v\f\u0085\u2028\u2029]")
	links  = regexp.MustCompile(`<a [^>]*href="([^"]*)"`)
	tags   = regexp.MustCompile(`<[^>]*>`)
	itsURL = regexp.MustCompile(`mailto:\S+`)
)

// lettersOf is what one reads of a name, without the signs in it.
func lettersOf(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.L, unicode.N) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// NameIsQuoted fails unless an email has the name of an organization as a name alone, in its
// text, its page and, where it has it there, its subject: with the one link of its button.
func NameIsQuoted(t testing.TB, what, subject string, l letter.Letter, name string) {
	t.Helper()
	text, page, err := letter.Render(l)
	if err != nil {
		t.Fatal(err)
	}
	if breaks.MatchString(subject) {
		t.Errorf("ORG-AC32 %s: the subject %q has more than one line", what, subject)
	}
	_, body, _ := strings.Cut(page, "</head>")
	seen := html.UnescapeString(tags.ReplaceAllString(body, " "))
	_, heading, _ := strings.Cut(page, "<title>")
	heading, _, _ = strings.Cut(heading, "</title>")
	for where, said := range map[string]string{"subject": subject, "text": itsURL.ReplaceAllString(text, ""), "page": seen, "title of the page": html.UnescapeString(heading)} {
		found := inQuotes.FindAllStringSubmatch(said, -1)
		if len(found) == 0 && (where == "text" || where == "page") {
			t.Errorf("ORG-AC32 %s: its %s has no name in quotes and set apart: %q", what, where, said)
		}
		for _, one := range found {
			if lettersOf(one[1]) != lettersOf(name) {
				t.Errorf("ORG-AC32 %s: its %s calls the organization %q, whose name is %q", what, where, one[1], name)
			}
			if loose := leads.FindString(one[1]); loose != "" {
				t.Errorf("ORG-AC32 %s: an email program makes a link of %q in the name in its %s", what, loose, where)
			}
			if ends := strings.IndexAny(one[1], likeQuotes); ends >= 0 {
				t.Errorf("ORG-AC32 %s: in its %s the quotes seem to end in the name: %q", what, where, one[1])
			}
			if strings.ContainsFunc(one[1], func(r rune) bool { return unicode.Is(unicode.Cf, r) }) {
				t.Errorf("ORG-AC32 %s: the name in its %s has a sign that nobody sees: %q", what, where, one[1])
			}
			if breaks.MatchString(one[1]) || turns.MatchString(one[1]) {
				t.Errorf("ORG-AC32 %s: the name in its %s breaks the line or turns it: %q", what, where, one[1])
			}
		}
		if rest := inQuotes.ReplaceAllString(said, ""); strings.Contains(strings.ToLower(rest), "zq") || strings.ContainsAny(rest, "“”\u202e") {
			t.Errorf("ORG-AC32 %s: its %s has something of the name outside its quotes: %q", what, where, rest)
		}
	}
	to := links.FindAllStringSubmatch(page, -1)
	if len(to) != 1 || l.Button == nil || html.UnescapeString(to[0][1]) != l.Button.URL {
		t.Errorf("ORG-AC32 %s: the page has the links %q, want its button alone", what, to)
	}
	if n := strings.Count(page, "<h1"); n != 1 || strings.Contains(page, "<b>") {
		t.Errorf("ORG-AC32 %s: the page has %d headings, and the name is HTML in it: %s", what, n, page)
	}
}

// TestAnInviteHasTheNameOfItsOrganizationInQuotes, whatever the name says.
func TestAnInviteHasTheNameOfItsOrganizationInQuotes(t *testing.T) { // ORG-AC32, ORG-AC11
	t.Parallel()
	for what, name := range HostileNames {
		e := inviteLetter("ada@people.example", name, service.Member, "https://forms.example/invite/x")
		NameIsQuoted(t, what, e.subject, e.Letter, name)
		if !inQuotes.MatchString(e.subject) {
			t.Errorf("ORG-AC32 %s: the subject names no organization in quotes: %q", what, e.subject)
		}
	}
}

// TestEveryEmailOfAnAccountSaysInItsTextWhatItsPageSays, with its link. Those about a limit are
// in limit_mail_test.go.
func TestEveryEmailOfAnAccountSaysInItsTextWhatItsPageSays(t *testing.T) { // ORG-AC32, ORG-R1, ORG-R2, ORG-R3, ORG-R7
	t.Parallel()
	a := &Accounts{Options: Options{BaseURL: "https://forms.example/"}}
	const to = "ada@people.example"
	for what, e := range map[string]email{
		"verify": a.verifyEmail("zz-link"), "an account already": a.accountAlready(to), "reset": a.newPassword(to, "zz-link"),
		"another address": a.newAddress(to, "zz-link"), "the notice to the old one": a.addressChanged("new@people.example", to),
		"invite": inviteLetter(to, "Acme", service.Admin, "https://forms.example/invite/zz-link"),
	} {
		SaysTheSame(t, what, e.Letter)
		if what != "the notice to the old one" && (e.Button == nil || !strings.HasPrefix(e.Button.URL, "https://forms.example/")) {
			t.Errorf("ORG-AC32 %s has the button %+v, want one that leads into the service", what, e.Button)
		}
	}
}

// SaysTheSame fails unless the plain text of an email has all words of its page, in their
// order, and where its button leads.
func SaysTheSame(t testing.TB, what string, l letter.Letter) {
	t.Helper()
	text, page, err := letter.Render(l)
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(page, "</head>")
	body = regexp.MustCompile(`<td class="b"[^>]*>f</td>`).ReplaceAllString(body, "") // the mark is a picture
	words := strings.Fields(html.UnescapeString(tags.ReplaceAllString(body, " ")))
	left := text
	for _, word := range words {
		_, after, found := strings.Cut(left, word)
		if !found {
			t.Errorf("ORG-AC32 %s: its page says %q, and its text does not, or not there: %q", what, word, text)
			return
		}
		left = after
	}
	if len(words) < 10 {
		t.Errorf("ORG-AC32 %s says no more than %q: this tests little", what, words)
	}
	if l.Button != nil && !strings.Contains(text, l.Button.Text+": "+l.Button.URL) {
		t.Errorf("ORG-AC32 %s: its text does not say where %q leads: %q", what, l.Button.Text, text)
	}
}
