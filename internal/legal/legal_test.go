package legal

import (
	"fmt"
	"html"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// The four legal texts of the hosted service (T63 of phase 6). What is expected comes from the spec
// (planning/specs/ready-to-launch.md, R3 and R4), from E4 and "What the four texts say" of the design, and
// from what the task says of the format. What holds each sentence is in held_test.go; how the
// pages look is in e2e/every-service-page.spec.ts.

// someValues are a full set, with a word or a number of its own in each place. All of it is made up.
func someValues() Values {
	return Values{
		Name: "Ada Example", Kind: "a person", Address: "1 Sample Street, 00000 Exampletown, Nowhereland",
		Contact: "hello@forms.example", Site: "https://forms.example", Law: "Nowhereland", Currency: "XTS",
		Helpers: []Helper{
			{"Sample Servers", "Farland", "the computer it all runs on", true},
			{"Example Mail", "Otherland", "sending our emails", true},
			{"Made-up Payments", "Thirdland", "taking payments", false},
		},
		NoticeDays: 101, BackupDays: 102, LogDays: 103, VisitDays: 104, TriesAgainDays: 105, UnpaidEndsDays: 106,
		SessionDays: 107, KnownBrowserDays: 108, InviteDays: 109, ExportDays: 110, VerifyHours: 111, QuestionHours: 112, UsedLinkMinutes: 113, MarkDays: 114, LetterDays: 115, Counts: true,
	}
}

// aText is a small text with this after its head.
func aText(body string) string {
	return "title: A page\nversion: 2027-01-15\nfrom: 2027-02-01\nchanged: The first version.\n\n" + body
}

// reads is a text that has to be readable.
func reads(t *testing.T, text string, v Values) Page {
	t.Helper()
	p, err := Read(text, v)
	if err != nil {
		t.Fatalf("LCH-R3 a text that is right is refused: %v\n%s", err, text)
	}
	return p
}

// pagesWith are the four texts with these values.
func pagesWith(t *testing.T, v Values) []Page {
	t.Helper()
	all, err := Pages(v)
	if err != nil {
		t.Fatalf("LCH-R4 with all that is needed there are no pages: %v", err)
	}
	return all
}

// pageAt is one of the four.
func pageAt(t *testing.T, v Values, path string) Page {
	t.Helper()
	for _, p := range pagesWith(t, v) {
		if p.Path == path {
			return p
		}
	}
	t.Fatalf("LCH-R3 there is no page at %s", path)
	return Page{}
}

var (
	betweenTags = regexp.MustCompile(`>\s+<`)
	aTag        = regexp.MustCompile(`<[^>]*>`)
)

// tagsOf are the tags of a page as they stand, and wordsOf what is read there.
func tagsOf(p Page) []string { return aTag.FindAllString(string(p.HTML), -1) }

func wordsOf(p Page) string {
	return strings.Join(strings.Fields(html.UnescapeString(aTag.ReplaceAllString(string(p.HTML), " "))), " ")
}

func TestATextBecomesAPage(t *testing.T) { // LCH-R3
	t.Parallel()
	p := reads(t, aText(`These are the terms at {{.Site}}. We are {{.Name}},
and this goes on.

## What you get
**Everything.** More [is here](/data), or [elsewhere](https://other.example/a?b=c#d).

- one thing
- **{{.TriesAgainDays}} days** and more

Then & last: 3 < 4 * 5.
{{range .Helpers}}- **{{.Name}}** ({{.Place}}): {{.For}}
{{end}}
## Who is near
{{range .Helpers}}{{if .Messages}}- {{.Name}}
{{end}}{{end}}
The end.
`), someValues())

	if p.Title != "A page" || p.Version != "2027-01-15" || !p.From.Equal(time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)) || p.Changed != "The first version." {
		t.Errorf("LCH-R3 its head is read as %q, %q, %s, %q", p.Title, p.Version, p.From, p.Changed)
	}
	want := `<p>These are the terms at https://forms.example. We are Ada Example, and this goes on.</p>` +
		`<h2>What you get</h2>` +
		`<p><strong>Everything.</strong> More <a href="/data">is here</a>, or <a href="https://other.example/a?b=c#d">elsewhere</a>.</p>` +
		`<ul><li>one thing</li><li><strong>105 days</strong> and more</li></ul>` +
		`<p>Then & last: 3 < 4 * 5.</p>` +
		`<ul><li><strong>Sample Servers</strong> (Farland): the computer it all runs on</li><li><strong>Example Mail</strong> (Otherland): sending our emails</li>` +
		`<li><strong>Made-up Payments</strong> (Thirdland): taking payments</li></ul>` +
		`<h2>Who is near</h2>` +
		`<ul><li>Sample Servers</li><li>Example Mail</li></ul>` +
		`<p>The end.</p>`
	got := strings.TrimSpace(betweenTags.ReplaceAllString(strings.Join(strings.Fields(string(p.HTML)), " "), "><"))
	if !strings.Contains(got, "Then &amp; last: 3 &lt; 4") {
		t.Errorf("LCH-R3 a sign that means something to a browser stands there as it was typed: %s", got)
	}
	if got = html.UnescapeString(got); got != want {
		t.Errorf("LCH-R3 the page is\n%s\nwant\n%s", got, want)
	}
	text := `A page

From February 1, 2027

These are the terms at https://forms.example. We are Ada Example, and this goes on.

What you get

Everything. More is here (https://forms.example/data), or elsewhere (https://other.example/a?b=c#d).

- one thing
- 105 days and more

Then & last: 3 < 4 * 5.

- Sample Servers (Farland): the computer it all runs on
- Example Mail (Otherland): sending our emails
- Made-up Payments (Thirdland): taking payments

Who is near

- Sample Servers
- Example Mail

The end.
`
	if p.Text != text {
		t.Errorf("LCH-R3 as plain text it is\n%s\nwant\n%s", p.Text, text)
	}
}

// TestAnAddressWithASlashAtTheEndMakesNoDoubleOne: BASE_URL may be written either way.
func TestAnAddressWithASlashAtTheEndMakesNoDoubleOne(t *testing.T) { // LCH-R3
	t.Parallel()
	v := someValues()
	v.Site += "/"
	if p := reads(t, aText("See [the page](/data).\n"), v); !strings.Contains(p.Text, "See the page (https://forms.example/data).") {
		t.Errorf("LCH-R3 the link in an email leads to %q", p.Text)
	}
}

// TestWhatCanNotBeReadIsAnError: nobody is to read half a text, or a mark that was meant for the program.
func TestWhatCanNotBeReadIsAnError(t *testing.T) { // LCH-R3
	t.Parallel()
	right := aText("All is well.\n")
	reads(t, right, someValues())
	cases := map[string]string{
		"nothing":                       "",
		"no head":                       "All is well.\n",
		"nothing after its head":        aText(""),
		"a key that nobody knows":       strings.Replace(right, "changed:", "colour: blue\nchanged:", 1),
		"a key twice":                   strings.Replace(right, "changed:", "title: Another\nchanged:", 1),
		"a day that is none":            strings.Replace(right, "from: 2027-02-01", "from: 2027-02-30", 1),
		"a version that is no day":      strings.Replace(right, "version: 2027-01-15", "version: two", 1),
		"a day in another way":          strings.Replace(right, "from: 2027-02-01", "from: 1.2.2027", 1),
		"a value that it isn't given":   aText("By {{.Nobody}}.\n"),
		"a value that isn't closed":     aText("By {{.Name}.\n"),
		"a list that isn't closed":      aText("{{range .Helpers}}- {{.Name}}\n"),
		"bold that isn't closed":        aText("This is **bold.\n"),
		"bold over two paragraphs":      aText("This is **bold.\n\nAnd** so on.\n"),
		"a heading of another size":     aText("### Deeper\nMore.\n"),
		"a heading that says nothing":   aText("## \nMore.\n"),
		"a tag":                         aText("This is <b>bold</b>.\n"),
		"a link to a script":            aText("See [this](javascript:alert(1)).\n"),
		"a link without https":          aText("See [this](http://other.example).\n"),
		"a link to nowhere":             aText("See [this]().\n"),
		"a link to a site without name": aText("See [this](//other.example).\n"),
		"a link without words":          aText("See [](/terms).\n"),
	}
	for _, key := range []string{"title", "version", "from", "changed"} {
		cases["no "+key] = regexp.MustCompile(`(?m)^`+key+`: .*\n`).ReplaceAllString(right, "")
		cases["an empty "+key] = regexp.MustCompile(`(?m)^`+key+`: .*$`).ReplaceAllString(right, key+": ")
	}
	for what, text := range cases {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			if p, err := Read(text, someValues()); err == nil {
				t.Errorf("LCH-R3 a text with %s is read as %q", what, p.HTML)
			}
		})
	}
}

// typed is what somebody may have typed into a setting. Each looks like something that the texts have.
var typed = []string{"<b>Ada</b>", "**Ada**", "Ada ** Example", "[Ada](https://evil.example)", "[Ada](javascript:alert(1))", "## Ada", "- Ada", "* Ada",
	"{{.Contact}}", "{{range .Helpers}}", "{{", "&amp;", "Ada & Söhne", `"><script>alert(1)</script>`, "'Ada'", `Ada \ Example`, "title: Ada", "Ada]b", "\uE000Ada\uE001", "%s", "$1"}

// TestAValueIsNeverMarkup: with it the page has the same tags as with a plain word, and shows it as it was typed.
func TestAValueIsNeverMarkup(t *testing.T) { // LCH-R4, E4
	t.Parallel()
	fields := []string{"Name", "Kind", "Address", "Contact", "Site", "Law", "Currency", "Helpers.Name", "Helpers.Place", "Helpers.For"}
	with := func(field, value string) Values {
		v := someValues()
		if of, is := strings.CutPrefix(field, "Helpers."); is {
			reflect.ValueOf(&v.Helpers[0]).Elem().FieldByName(of).SetString(value)
		} else {
			reflect.ValueOf(&v).Elem().FieldByName(field).SetString(value)
		}
		return v
	}
	sample := aText("{{.Name}}, {{.Kind}}.\n\n{{.Address}} **{{.Contact}}** {{.Site}}\n\n- {{.Law}}\n- [{{.Currency}}](/terms)\n\n{{range .Helpers}}- {{.Name}} {{.Place}}\n- **{{.For}}**\n{{end}}")
	all := func(v Values) []Page { return append([]Page{reads(t, sample, v)}, pagesWith(t, v)...) }
	for _, field := range fields {
		const word = "Qwxz"
		tame := all(with(field, word))
		if !strings.Contains(wordsOf(tame[0]), word) {
			t.Fatalf("the small text has no %s, so this looks at nothing", field)
		}
		for _, value := range typed {
			if field == "Site" && strings.ContainsAny(value, "{ ") {
				value = strings.NewReplacer("{", "(", " ", "+").Replace(value) // BASE_URL has none
			}
			for n, p := range all(with(field, value)) {
				if got, want := tagsOf(p), tagsOf(tame[n]); !slices.Equal(got, want) {
					t.Errorf("LCH-R4 with the %s %q %q has the tags %q\nwant %q", field, value, p.Title, got, want)
				}
				said := strings.Join(strings.Fields(strings.ReplaceAll(wordsOf(tame[n]), word, value)), " ")
				if got := wordsOf(p); got != said {
					t.Errorf("LCH-R4 with the %s %q %q reads\n%s\nwant\n%s", field, value, p.Title, got, said)
				}
				if field == "Site" {
					continue // each link of the plain text has it too
				}
				if want := strings.ReplaceAll(tame[n].Text, word, value); p.Text != want {
					t.Errorf("LCH-R4 with the %s %q the plain text of %q is\n%s\nwant\n%s", field, value, p.Title, p.Text, want)
				}
			}
		}
	}
}

// TestNothingIsSaidWithAValueMissing: a sentence without a name or with 0 days is worse than no start.
func TestNothingIsSaidWithAValueMissing(t *testing.T) { // LCH-R4, LCH-AC4, E4
	t.Parallel()
	pagesWith(t, someValues())
	refused := func(what, name string, v Values) {
		t.Helper()
		if _, err := Pages(v); err == nil {
			t.Errorf("LCH-AC4 with %s there are pages", what)
		} else if !strings.Contains(err.Error(), name) {
			t.Errorf("LCH-AC4 with %s it does not name %s: %v", what, name, err)
		}
	}
	of := reflect.TypeOf(Values{})
	for i := range of.NumField() {
		name := of.Field(i).Name
		switch of.Field(i).Type.Kind() {
		case reflect.String:
			for _, value := range []string{"", " ", "\u00a0\t"} {
				v := someValues()
				reflect.ValueOf(&v).Elem().Field(i).SetString(value)
				refused(fmt.Sprintf("the %s %q", name, value), name, v)
			}
		case reflect.Int:
			for _, value := range []int64{0, -1} {
				v := someValues()
				reflect.ValueOf(&v).Elem().Field(i).SetInt(value)
				refused(fmt.Sprintf("%d %s", value, name), name, v)
			}
		default:
			if name != "Helpers" && name != "Counts" { // where nothing is counted that is said (hosted_usage_test.go)
				t.Errorf("nobody says here what a missing %s is", name)
			}
		}
	}
	v := someValues()
	v.Helpers = nil
	refused("no helpers", "Helpers", v)
	// "These companies may come near your messages:" with nothing after it. The server is always one.
	v = someValues()
	for i := range v.Helpers {
		v.Helpers[i].Messages = false
	}
	refused("nobody who comes near the messages", "Helpers", v)
	for _, name := range []string{"Name", "Place", "For"} {
		v = someValues()
		reflect.ValueOf(&v.Helpers[1]).Elem().FieldByName(name).SetString(" ")
		refused("a helper without its "+name, "Helpers", v)
	}
}

// filesOf are the files of the four pages, in the order in which they are drawn.
var filesOf = []struct{ path, file, title string }{
	{"/terms", "texts/terms.txt", "Terms"}, {"/privacy", "texts/privacy.txt", "Privacy"},
	{"/acceptable-use", "texts/use.txt", "Acceptable use"}, {"/data", "texts/data.txt", "Who is responsible for the data"},
}

func contentOf(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestThereAreFourPagesEachWithItsVersionAndItsDay(t *testing.T) { // LCH-R3, web.legal
	t.Parallel()
	all := pagesWith(t, someValues())
	if len(all) != len(filesOf) {
		t.Fatalf("LCH-R3 there are %d pages, want %d", len(all), len(filesOf))
	}
	versions := map[string]string{}
	for n, want := range filesOf {
		p, head := all[n], contentOf(t, want.file)
		if p.Path != want.path || p.Title != want.title {
			t.Errorf("LCH-R3 page %d is %q at %s, want %q at %s", n+1, p.Title, p.Path, want.title, want.path)
		}
		if _, err := time.Parse(time.DateOnly, p.Version); err != nil || !strings.Contains(head, "\nversion: "+p.Version+"\n") {
			t.Errorf("LCH-R3 the version of %s is %q, want the day that stands in its file", p.Path, p.Version)
		}
		if p.From.IsZero() || !strings.Contains(head, "\nfrom: "+p.From.Format(time.DateOnly)+"\n") || p.Changed == "" {
			t.Errorf("LCH-R3 %s holds from %s and changed %q, want what stands in its file", p.Path, p.From, p.Changed)
		}
		versions[p.Path] = p.Version
	}
	// These two are part of the terms, and it is the version of the terms that an account keeps.
	for _, part := range []string{"/acceptable-use", "/data"} {
		if versions["/terms"] < versions[part] {
			t.Errorf("LCH-R3 %s is of %s and the terms, which it is part of, of %s: nobody is asked about what is new in it", part, versions[part], versions["/terms"])
		}
	}
}

// TestEveryPageIsWhole: nothing of the marks is left, and every value and helper stands where it belongs.
func TestEveryPageIsWhole(t *testing.T) { // LCH-R3, LCH-R4
	t.Parallel()
	for _, p := range pagesWith(t, someValues()) {
		for _, left := range []string{"{{", "}}", "**", "](", "<no value>", "##", "[]"} {
			if strings.Contains(wordsOf(p), left) || strings.Contains(p.Text, left) {
				t.Errorf("LCH-R3 %s shows %q", p.Path, left)
			}
		}
		if len(wordsOf(p)) < 1000 || strings.Count(string(p.HTML), "<h2") < 4 {
			t.Errorf("LCH-R3 %s is not the whole text: %q", p.Path, wordsOf(p))
		}
	}
	for path, all := range map[string][]string{
		"/terms": {`between you and Ada Example, a person ("we"). You can reach us at hello@forms.example or by post at 1 Sample Street, 00000 Exampletown, Nowhereland.`,
			"using Formward at https://forms.example.", "The law of Nowhereland applies", "or 100 XTS if that is more", "try again after 105 days.", "paid after 106 days,",
			"at least 101 days and at most 60 days"},
		"/privacy": {"Ada Example, a person, runs Formward at https://forms.example and is in charge of your data.", "signed in, for 107 days",
			"with your link, for 111 hours, one that you opened an invite, for 109 days", "signed in before, for 108 days", "A finished export: 110 days.",
			"goes by itself after its link has ended. When an account is deleted, its number can stay in our records. It leads to nobody. If we delete it and can't reach you",
			"asked to be let in, or which plan you chose on our website, for 112 hours", "one remembers, for 113 minutes, that you used a link", "emergencies: about 102 days, as long as a newer copy is made every day.", "Lines in our logs: 103 days.", "Visits: 104 days.", "at least 101 days before.",
			`one says "don't count my visits", if you asked for that Your browser also remembers whether you folded the menu.`,
			"your email address and your password. If you change your address while you are in an organization, we keep the former one until your account or that organization is deleted. The password",
			"To stop counting the steps of an account you already have, write to hello@forms.example.",
			"When a new company helps us, we tell the owners of every organization, as long before, unless we have to replace one at once.",
			"The postal address you give for emails to your waitlist. From then on it stands at the foot of each of them, and of the ones that confirm a sign-up, so everybody who gets one can read it. Each organization has a database of its own. We do with it only what Formward does for you. People at our side look into it only",
			"Sample Servers (Farland): the computer it all runs on", "Example Mail (Otherland): sending our emails", "Made-up Payments (Thirdland): taking payments"},
		"/acceptable-use": {"Write to hello@forms.example with the address",
			"Every email has the name of your organization and a link to leave the list. An email to the whole list never goes out without your postal address.",
			"Whoever leaves stays out, unless they sign up again themselves."},
		"/data": {"We, Ada Example, keep and pass on", "at least 101 days ahead.", "still have it for about 102 days", "The law of Nowhereland applies to us.",
			"it is deleted from our databases. Traces can stay in their files until new data takes their place.",
			"The search looks through the messages in your inbox. Held ones have their own page, and a sign-up stands in the waitlist it came to. Whoever you remove from a waitlist goes from the record of the emails it was sent, too. If they had left by themselves before, a scrambled mark of their address stays with the list, so that no form adds them again by itself. If they write to us,",
			"For your own account, for payments and for visits to our website we decide ourselves, and the page Privacy",
			"Sample Servers (Farland): the computer it all runs on", "Example Mail (Otherland): sending our emails"},
	} {
		is := pageAt(t, someValues(), path)
		// The words between tags are set apart by a blank here, also before a full stop.
		words := regexp.MustCompile(` ([.,:;?!)])`).ReplaceAllString(wordsOf(is), "$1")
		plain := strings.Join(strings.Fields(is.Text), " ")
		for _, one := range all {
			if !strings.Contains(words, one) {
				t.Errorf("LCH-R4 %s does not say %q", path, one)
			}
			if !strings.Contains(plain, one) {
				t.Errorf("LCH-R4 %s as plain text does not say %q", path, one)
			}
		}
	}
	// What misuse is looked for in, in the paragraph of what keeps the service safe.
	_, safe, _ := strings.Cut(strings.Join(strings.Fields(pageAt(t, someValues(), "/privacy").Text), " "), "To keep the service safe:")
	safe, _, _ = strings.Cut(safe, "How we count visits")
	for _, words := range []string{"scrambled mark", `an email address that refused an email, for up to \d+ days, to find misuse`} { // how many: hosted_owner_tools_test.go
		if !regexp.MustCompile(words).MatchString(safe) {
			t.Errorf("LCH-R3 of what keeps the service safe, /privacy does not say %q: %s", words, safe)
		}
	}
	// Who never comes near a message is not said to.
	if data := pageAt(t, someValues(), "/data"); strings.Contains(wordsOf(data), "Made-up Payments") {
		t.Error("LCH-R3 the page about the messages names a company that comes near none")
	}
}

// writtenOut are the numbers that stand in a text itself, each with why no part of the program could give it. All others
// are filled in.
var writtenOut = map[string]string{
	"from the 1st to the 1st": "the first day of a month", "changes on the next 1st": "the same",
	"within 60 days of a payment": "Stripe's rule", "at least 90 days before": "what the operator promises", "at least 14 days before": "the same",
	"for example within 14 days": "a law", "at most 60 days before": "what the operator promises",
	"in the 12 months before": "what is answered for", "or 100 {{.Currency}}": "the same",
	"We answer within 30 days": "what the operator promises", "we will say within 30 days": "the same",
}

func TestEveryNumberInATextComesFromTheProgram(t *testing.T) { // LCH-R3
	t.Parallel()
	used := map[string]bool{}
	for _, one := range filesOf {
		_, body, _ := strings.Cut(contentOf(t, one.file), "\n\n")
		body = strings.Join(strings.Fields(body), " ")
		for _, phrase := range regexp.MustCompile(`\([^)]*\)`).FindAllString(body, -1) { // addresses
			if strings.HasPrefix(phrase, "(http") {
				body = strings.ReplaceAll(body, phrase, "")
			}
		}
		for phrase := range writtenOut {
			if strings.Contains(body, phrase) {
				used[phrase] = true
				body = strings.ReplaceAll(body, phrase, "")
			}
		}
		for _, at := range regexp.MustCompile(`\d+`).FindAllStringIndex(body, -1) {
			t.Errorf("LCH-R3 %s has a number written in it: %q. Fill it in, or say in writtenOut why nobody can", one.file, body[max(0, at[0]-40):min(len(body), at[1]+20)])
		}
	}
	for phrase := range writtenOut {
		if !used[phrase] {
			t.Errorf("no text says %q any more: take it off writtenOut", phrase)
		}
	}
}

// TestThePartsThatTheTermsNameAreThere: "Changes to these terms" says by their headings which of them may change.
func TestThePartsThatTheTermsNameAreThere(t *testing.T) { // LCH-R3
	t.Parallel()
	_, body, _ := strings.Cut(contentOf(t, "texts/terms.txt"), "\n\n")
	_, changes, _ := strings.Cut(body, "\n## Changes to these terms\n")
	changes, _, _ = strings.Cut(changes, "\n\n")
	named := regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(changes, -1)
	if len(named) < 5 {
		t.Fatalf("LCH-R3 the terms name %d parts that may change: %q", len(named), changes)
	}
	for _, one := range named {
		if !strings.Contains(body, "\n## "+one[1]+"\n") {
			t.Errorf("LCH-R3 the terms name a part %q, and have none", one[1])
		}
	}
}

// TestTheSummaryIsTheFirstSentence: a search shows it below the title, where a link has no address and a name with a full
// stop in it ends nothing.
func TestTheSummaryIsTheFirstSentence(t *testing.T) { // LCH-R3, LCH-AC3
	t.Parallel()
	v := someValues()
	v.Name = "Dr. Ada <b>Example</b>, Ph. D."
	for body, want := range map[string]string{
		"This is short. This is more.\n\nAnd more.":                     "This is short.",
		"This is all of it.\n\nAnd more.":                               "This is all of it.",
		"## A heading. With two\n\n- one. And two\n\nThis is it. More.": "This is it.",
		"It is **bold, and** short. More.":                              "It is bold, and short.",
		"It is part of the [terms](/terms) here. More.":                 "It is part of the terms here.",
		"It is between you and {{.Name}} from now on. More.":            "It is between you and " + v.Name + " from now on.",
		"It is on two\nlines of the file. More.":                        "It is on two lines of the file.",
	} {
		if got := reads(t, aText(body), v).Summary; got != want {
			t.Errorf("LCH-AC3 the first sentence of %q is %q, want %q", body, got, want)
		}
	}
}

// ownVersions says which of the two pages that are part of the terms have a version of their own, or a day of their own.
func ownVersions(pages []Page) (wrong []string) {
	at := func(path string) Page {
		return pages[slices.IndexFunc(pages, func(p Page) bool { return p.Path == path })]
	}
	terms := at("/terms")
	for _, path := range []string{"/acceptable-use", "/data"} {
		if one := at(path); one.Version > terms.Version || one.From.After(terms.From) {
			wrong = append(wrong, fmt.Sprintf("%s is of %s and holds from %s, and the terms are of %s and hold from %s: a change of it needs a new version of the terms", path, one.Version, one.Day, terms.Version, terms.Day))
		}
	}
	return wrong
}

// TestNoPartOfTheTermsIsNewerThanTheTerms: "Acceptable use" and "Who is responsible for the data" belong to them, so
// everybody is told of a change and asked for it, which only a new version of the terms does.
func TestNoPartOfTheTermsIsNewerThanTheTerms(t *testing.T) { // LCH-R3, LCH-R5
	t.Parallel()
	pages := pagesWith(t, someValues())
	if wrong := ownVersions(pages); len(wrong) > 0 {
		t.Errorf("LCH-R5 %s", strings.Join(wrong, "\n"))
	}
	// The check sees one that is changed alone, by its version or by its day; the page about privacy is no part of them.
	for path, wrong := range map[string]int{"/terms": 0, "/privacy": 0, "/acceptable-use": 1, "/data": 1} {
		for how, changes := range map[string]func(p *Page){
			"another version": func(p *Page) { p.Version = "2999-01-01" },
			"another day":     func(p *Page) { p.From = p.From.AddDate(0, 0, 1) },
		} {
			tried := slices.Clone(pages)
			for i := range tried {
				if tried[i].Path == path {
					changes(&tried[i])
				}
			}
			if got := ownVersions(tried); len(got) != wrong {
				t.Errorf("with %s of %s alone the check says %q, want %d", how, path, got, wrong)
			}
		}
	}
}

// TestTheGuideSaysWhatAChangeOfATextNeeds of whoever runs the service.
func TestTheGuideSaysWhatAChangeOfATextNeeds(t *testing.T) { // LCH-R3, LCH-R5
	t.Parallel()
	_, rest, there := strings.Cut(contentOf(t, "../../docs/hosted.md"), "### When something changes")
	if !there {
		t.Fatal("docs/hosted.md has nothing on what happens when something changes")
	}
	section, _, _ := strings.Cut(rest, "\n#")
	// What stands together in one point of the list, or in one paragraph.
	var points []string
	for _, one := range regexp.MustCompile(`\n\s*\n|\n- `).Split(section, -1) {
		points = append(points, strings.Join(strings.Fields(one), " "))
	}
	for what, words := range map[string][]string{
		"a change of a page that belongs to the terms": {"Acceptable use", "Who is responsible for the data", "needs a new version of the terms", "`changed`"},
		"another text about privacy":                   {"privacy", "`from`", "30 days"},
		"a company that helps":                         {"company", "35 days"},
		"whoever could not be told":                    {"could not be told", "asked"},
	} {
		if !slices.ContainsFunc(points, func(point string) bool {
			return !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(point, word) })
		}) {
			t.Errorf("LCH-R3 docs/hosted.md says nothing of %s with %q in one place", what, words)
		}
	}
	if strings.Contains(strings.Join(points, " "), "is not asked to accept anything") {
		t.Error("LCH-R5 docs/hosted.md says that whoever got no email is not asked, and they are")
	}
}

// TestNothingIsSaidOfVisitsWhereNoneAreCounted, and no heading is left over. That an install tells how it is used, once it is
// told to, stands on the page always.
func TestNothingIsSaidOfVisitsWhereNoneAreCounted(t *testing.T) { // LCH-R3, LCH-R7
	t.Parallel()
	v := someValues()
	counted := pageAt(t, v, "/privacy")
	v.Counts = false
	without := pageAt(t, v, "/privacy")
	for _, words := range []string{"How we count visits", "OpenPanel", "104 days", "that day's number", "stop counting the steps"} {
		if !strings.Contains(counted.Text, words) {
			t.Errorf("LCH-R3 where visits are counted the page about privacy does not say %q", words)
		}
		if strings.Contains(without.Text, words) || strings.Contains(wordsOf(without), words) {
			t.Errorf("LCH-R3 where none are counted the page about privacy says %q", words)
		}
	}
	const own = "A Formward that runs on somebody's own server tells us once a week, only if its owner turned that on,"
	for when, p := range map[string]Page{"counted": counted, "not counted": without} {
		if !strings.Contains(p.Text, own) || !slices.Contains(p.Headings(), "A Formward on your own server") {
			t.Errorf("LCH-R3 where visits are %s the page about privacy does not say %q under its heading", when, own)
		}
	}
	if a, b := len(counted.Headings()), len(without.Headings()); b != a-1 {
		t.Errorf("LCH-R3 where none are counted there are %d headings, want one less than %d", b, a)
	}
}

// TestWhereNoVisitIsCountedNoPageSpeaksOfThem: not of who decides about them either. The cookie of the page to say no is named
// always: that page promises that the pages of whoever presses its button are left out if they are ever counted.
func TestWhereNoVisitIsCountedNoPageSpeaksOfThem(t *testing.T) { // LCH-R3, LCH-R7
	t.Parallel()
	v := someValues()
	v.Counts = false
	for _, p := range pagesWith(t, v) {
		for _, words := range []string{"visits to our website", "104 days"} {
			if strings.Contains(p.Text, words) || strings.Contains(wordsOf(p), words) {
				t.Errorf("LCH-R3 where no visits are counted %s says %q", p.Path, words)
			}
		}
	}
	plain := func(path string) string { return strings.Join(strings.Fields(pageAt(t, v, path).Text), " ") }
	for path, words := range map[string]string{
		"/data":    "For your own account and for payments we decide ourselves, and the page Privacy",
		"/privacy": `so that somebody else's wrong passwords don't lock you out - one says "don't count my visits", if you asked for that Your browser also remembers whether you folded the menu.`,
	} {
		if is := plain(path); !strings.Contains(is, words) {
			t.Errorf("LCH-R3 where no visits are counted %s does not say %q: %.300q", path, words, is[max(0, strings.Index(is, "decide ourselves")-100):])
		}
	}
}

// TestTheGuideSaysToTellBeforeALimitGoesDown: the terms promise it, and what is changed in Stripe holds at once for everybody.
func TestTheGuideSaysToTellBeforeALimitGoesDown(t *testing.T) { // LCH-R3
	t.Parallel()
	_, rest, there := strings.Cut(contentOf(t, "../../docs/hosted.md"), "### What the service does with it")
	if !there {
		t.Fatal("docs/hosted.md has nothing on what the service does with the plans")
	}
	section, _, _ := strings.Cut(rest, "\n#")
	words := []string{"lower limit", "at once", "`formward tell`", fmt.Sprint(NoticeDays, " days")}
	for _, point := range regexp.MustCompile(`\n\s*\n|\n- `).Split(section, -1) {
		if !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(strings.Join(strings.Fields(point), " "), word) }) {
			return
		}
	}
	t.Errorf("LCH-R3 docs/hosted.md, where it says what a change in Stripe does, has no point with %q together", words)
}
