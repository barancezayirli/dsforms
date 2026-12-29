package main

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
)

// "See the email" on the page of a freebie (T42 of phase 4): the email of form.freebie.file and .link in
// planning/design/sketch/gen/b3.py, which leads to email.freebie.file. And what "Send again" of an old page
// says of a message that is in the inbox no more.

const seeTheEmail = "See the email"

// seesIt opens what "See the email" of a form's freebie leads to.
func seesIt(t *testing.T, item string, v *visitor, page string) answer {
	t.Helper()
	to := hrefs(must(t, v.get(page), http.StatusOK), seeTheEmail)
	if len(to) != 1 {
		t.Fatalf("%s %s has %q of %q, want one", item, page, to, seeTheEmail)
	}
	return must(t, v.get(to[0]), http.StatusOK)
}

// isAsBefore says what of the data changed since, but who is signed in.
func (g *giving) isAsBefore(item string, before map[string][]string) {
	g.t.Helper()
	for table, rows := range g.rows() {
		if table != "sessions" && !slices.Equal(rows, before[table]) {
			g.t.Errorf("%s changed %s from\n%s\nto\n%s", item, table, strings.Join(before[table], "\n"), strings.Join(rows, "\n"))
		}
	}
}

func (g *giving) rows() map[string][]string {
	g.t.Helper()
	return allRows(g.t, value(g.t, g.s.DB(), "SELECT file FROM pragma_database_list WHERE name = 'main'"))
}

// aLinkTo is where a link of a page leads.
var aLinkTo = regexp.MustCompile(`href="([^"]*)"`)

// TestTheEmailIsSeenAsAVisitorGetsIt: a visitor of the made-up name and address gets the same words.
func TestTheEmailIsSeenAsAVisitorGetsIt(t *testing.T) { // ACT-AC34, form.freebie.file, .link, email.freebie.file
	t.Parallel()
	const guide = "https://elsewhere.example/guide"
	for name, gives := range map[string]store.Freebie{
		"a file": {Name: "Price list 2027.pdf"}, "a link": {Link: guide, Name: "the guide"}, "a link with no name": {Link: guide},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newGiving(t)
			item := "ACT-AC34 " + name + ", seen:"
			gives.Text = "Dear {{name}}, we write to {{email}} today.\n\n{{position}}, Ada"
			gives.Subject = "The first"
			g.gives(gives, priceList)
			if first := seesIt(t, item, g.v, itsFreebie); !strings.Contains(first.words, "The first") {
				t.Errorf("%s the email says %q", item, first.words)
			}
			gives.Subject = "Prices for {{name}}"
			g.gives(gives, priceList)
			seen := seesIt(t, item, g.v, itsFreebie)
			m := regexp.MustCompile(`Dear (.+?), we write to (\S+@\S+) today\.`).FindStringSubmatch(seen.words)
			if m == nil || strings.Contains(m[1]+m[2], "{{") {
				t.Fatalf("%s the email says %q, want a made-up name and address in it", item, seen.words)
			}
			// Whoever writes back to it, or copies it, reaches nobody.
			if !regexp.MustCompile(`@([a-z0-9-]+\.)*example(\.(com|net|org))?$`).MatchString(m[2]) {
				t.Errorf("%s the made-up address is %q, which may be somebody's", item, m[2])
			}
			g.asks(m[1], m[2])
			e := g.got(item, m[2], 1)[0]
			if want := piece(seen, "the email that came", e.HTML).words; seen.words != want {
				t.Errorf("%s the email reads\n%q\nand whoever fills in the form gets\n%q", item, seen.words, want)
			}
			if !strings.HasPrefix(seen.header.Get("Content-Type"), "text/html") {
				t.Errorf("%s it is a %s", item, seen.header.Get("Content-Type"))
			}
		})
	}
}

// TestSeeingTheEmailDoesNothing: no email, no key, nobody on the list, and its button gives nothing, to
// whoever presses it.
func TestSeeingTheEmailDoesNothing(t *testing.T) { // ACT-AC34, form.freebie.file
	t.Parallel()
	const guide = "https://elsewhere.example/guide"
	for name, gives := range map[string]store.Freebie{"a file": {Name: "Price list 2027.pdf"}, "a link": {Link: guide, Name: "the guide"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newGiving(t)
			item := "ACT-AC34 " + name + ", seen:"
			g.gives(gives, priceList)
			g.asks("Elif", "elif@example.com") // so that there is a key it could show
			g.got(item, "elif@example.com", 1)
			before := everything(t, g.s)
			var seen answer
			for range 5 {
				seen = seesIt(t, item, g.v, itsFreebie)
			}
			links := aLinkTo.FindAllStringSubmatch(seen.body, -1)
			if len(links) == 0 {
				t.Errorf("%s the email has no button", item)
			}
			for _, link := range links {
				to := strings.TrimPrefix(html.UnescapeString(link[1]), site)
				if strings.Contains(to, "elsewhere.example") {
					t.Errorf("%s the email leads to %q, where the freebie is", item, to)
				}
				if !strings.HasPrefix(to, "/") {
					continue // nowhere
				}
				for who, v := range map[string]*visitor{"the owner": g.v, "a visitor": newVisitor(t, g.r)} {
					for _, path := range []string{to, strings.TrimSuffix(to, "/") + "/file"} {
						if a := v.get(path); strings.Contains(a.body, string(priceList)) || strings.Contains(a.body+a.to, "elsewhere.example") || strings.Contains(a.words, hereItIs) {
							t.Errorf("%s its button gives the freebie to %s at %s: %d", item, who, path, a.status)
						}
					}
				}
			}
			g.settled()
			if after := everything(t, g.s); after != before {
				t.Errorf("%s seeing it changed the data, from\n%s\nto\n%s", item, before, after)
			}
			if n := len(g.box.Got()); n != 1 {
				t.Errorf("%s %d emails went out, want the one of the visitor", item, n)
			}
			if _, lines := g.whoGot(); len(lines) != 1 {
				t.Errorf("%s \"Who got it\" has %d lines, want the visitor's", item, len(lines))
			}
			g.startsAgain()
			if n := len(g.box.Got()); n != 1 {
				t.Errorf("%s after the next start %d emails went out, want one", item, n)
			}
		})
	}
}

// TestMarkupInTheEmailIsShownAsTyped, in all that an owner types and in the name of the form.
func TestMarkupInTheEmailIsShownAsTyped(t *testing.T) { // ACT-AC34, form.freebie.file
	t.Parallel()
	g := newGiving(t)
	const typed = `</style></title><script>zz()</script><img src=x onerror=zz()><a href="javascript:zz()">zz</a><b>bold</b>`
	g.sql("UPDATE forms SET name = 'Quote <script>zz()</script>' WHERE id = 'f1'")
	g.gives(store.Freebie{Name: typed + ".pdf", Subject: typed + " a", Text: typed + " b {{name}}"}, priceList)
	seen := seesIt(t, "ACT-AC34", g.v, itsFreebie)
	for _, el := range seen.elements {
		if el.name == "script" || el.name == "img" || el.name == "b" || el.attr("onerror") != "" || strings.HasPrefix(strings.ToLower(el.attr("href")), "javascript") {
			t.Errorf("ACT-AC34 what an owner typed is markup in the email: <%s>", el.name)
		}
	}
	for _, words := range []string{typed + " a", typed + " b", typed + ".pdf", "Quote <script>zz()</script>"} {
		if !strings.Contains(seen.words, strings.Join(strings.Fields(words), " ")) {
			t.Errorf("ACT-AC34 the email does not show %q as it was typed: %q", words, seen.words)
		}
	}
}

// TestSeeTheEmailIsThereWhereSomethingIsGiven, also where no email can go out: form.freebie.nomail has it.
func TestSeeTheEmailIsThereWhereSomethingIsGiven(t *testing.T) { // ACT-AC34, form.freebie.none, .nomail
	t.Parallel()
	g := newGiving(t)
	to := hrefs(must(t, g.v.get(itsFreebie), http.StatusOK), seeTheEmail)
	if len(to) != 1 {
		t.Fatalf("ACT-AC34 the page has %q of %q, want one", to, seeTheEmail)
	}
	if a := newVisitor(t, g.r).get(to[0]); !strings.HasPrefix(a.to, "/admin/login") {
		t.Errorf("ACT-AC34 somebody who is not signed in is answered %d to %q", a.status, a.to)
	}
	aForm(t, g.s, "f2", "Contact")
	none := strings.Replace(to[0], "/f1/", "/f2/", 1)
	if none == to[0] {
		t.Fatalf("ACT-AC34 %q leads to %q, which does not name the form", seeTheEmail, to[0])
	}
	if links := hrefs(must(t, g.v.get("/admin/forms/f2/freebie"), http.StatusOK), seeTheEmail); len(links) != 0 {
		t.Errorf("ACT-AC34 a form that gives nothing leads to an email: %q", links)
	}
	for what, path := range map[string]string{"a form that gives nothing": none, "no form": strings.Replace(to[0], "/f1/", "/never/", 1)} {
		if a := g.v.get(path); a.status != http.StatusNotFound {
			t.Errorf("ACT-AC34 the email of %s is answered %d to %q, want 404", what, a.status, a.to)
		}
	}
	g.withoutMail()
	if seen := seesIt(t, "ACT-AC34 with no mail server", g.v, itsFreebie); !strings.Contains(seen.words, theSubject) {
		t.Errorf("ACT-AC34 with no mail server the email says %q", seen.words)
	}
	if err := g.s.RemoveFreebie("f1"); err != nil {
		t.Fatal(err)
	}
	if a := g.v.get(to[0]); a.status != http.StatusNotFound || len(hrefs(g.v.get(itsFreebie), seeTheEmail)) != 0 {
		t.Errorf("ACT-AC34 once nothing is given the email is answered %d, want 404 and no button", a.status)
	}
}

// TestTheEmailOfAnOrganizationIsSeenByWhoMayChangeTheForm, and takes none of the month's or the day's.
func TestTheEmailOfAnOrganizationIsSeenByWhoMayChangeTheForm(t *testing.T) { // ACT-AC34, ORG-AC9, ORG-AC16, ACT-R17
	t.Parallel()
	g := givesByEmail(t)
	owner := g.as(g.ada, g.acme)
	to := hrefs(must(t, owner.get(owner.root+itsFreebie), http.StatusOK), seeTheEmail)
	if len(to) != 1 || !strings.HasPrefix(to[0], owner.root+"/admin/forms/f1/") {
		t.Fatalf("ACT-AC34 %q leads to %q, want an address of the organization", seeTheEmail, to)
	}
	g.goesOn(time.Hour) // what the service sends by itself is out
	had := len(g.box.Got())
	used, err := g.main.EmailsUsed(g.acme)
	if err != nil {
		t.Fatal(err)
	}
	var seen answer
	for range 5 {
		seen = must(t, owner.get(to[0]), http.StatusOK)
	}
	g.goesOn(time.Hour)
	g.emailsUsed("ACT-R17 by looking at the email", used)
	if n := len(g.box.Got()) - had; n != 0 {
		t.Errorf("ACT-AC34 looking at it sent %d emails", n)
	}
	name := value(t, g.main.DB(), "SELECT name FROM organizations WHERE id = ?", g.acme)
	if !strings.Contains(seen.words, name) {
		t.Errorf("E71 the email says %q, want the organization %q at its top", seen.words, name)
	}
	mia, ben := g.as(g.mia, g.acme), g.as(g.ben, g.box2())
	if wrong := isRefusal(mia, "GET", mia.get(to[0])); wrong != "" {
		t.Errorf("ORG-AC16 a member who opens the email: %s", wrong)
	}
	for what, path := range map[string]string{"theirs": to[0], "their form in his": strings.Replace(to[0], owner.root, ben.root, 1)} {
		if a := ben.get(path); a.status != http.StatusNotFound || strings.Contains(a.body, "list.pdf") {
			t.Errorf("ORG-AC9 the owner of another organization opens %s: %d, want 404", what, a.status)
		}
	}
	g.allows(plan.Change{Emails: number(0)})
	if seen := seesIt(t, "form.freebie.plan", owner, owner.root+itsFreebie); !strings.Contains(seen.words, name) {
		t.Errorf("ACT-AC34 with no email in the plan it says %q", seen.words)
	}
	// Whose name it has is no matter of the plan.
	no := false
	g.allows(plan.Change{Freebie: &no})
	if a := must(t, owner.get(to[0]), http.StatusOK); a.words != seen.words {
		t.Errorf("E71 with no freebie in the plan it says\n%q\nwant\n%q", a.words, seen.words)
	}
	if _, err := g.main.DB().Exec("ALTER TABLE plans RENAME TO zz_plans"); err != nil {
		t.Fatal(err)
	}
	// Only our line goes by the plan, and one that can't be read shows none (ACT-R19).
	without, named := strings.CutSuffix(seen.words, " "+madeWith)
	if !named {
		t.Fatalf("ACT-AC41 the email of a plan that nobody switched it off in does not end with our name: %q", seen.words)
	}
	if a := must(t, owner.get(to[0]), http.StatusOK); a.words != without {
		t.Errorf("E71 while the plan can't be read it says\n%q\nwant\n%q", a.words, without)
	}
}

// TestSendAgainOfAMessageThatIsInTheInboxNoMoreIsRefused at the press, with why: a message that is held,
// spam or deleted by now is answered alike, and keeps how its email ended.
func TestSendAgainOfAMessageThatIsInTheInboxNoMoreIsRefused(t *testing.T) { // ACT-AC38, E10, ORG-E1
	t.Parallel()
	for name, gone := range map[string]func(g *giving, id string){
		"held": func(g *giving, id string) {
			g.sql("UPDATE submissions SET is_held = 1, held_at = datetime('now') WHERE id = '" + id + "'")
		},
		"spam": func(g *giving, id string) { g.isSpam(id) },
		"deleted": func(g *giving, id string) {
			g.sql("PRAGMA foreign_keys = ON", "DELETE FROM submissions WHERE id = '"+id+"'")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newGiving(t)
			g.mailSays("550 no such mailbox")
			id := g.asks("Elif", "elif@example.com")
			g.mailSays("")
			_, lines := g.whoGot()
			to := lineFor(t, "ACT-AC38", lines, "Elif").again
			if to == nil {
				t.Fatalf("ACT-AC38 the line has no %q: %q", sendItAgain, lines[0].words)
			}
			gone(g, id)
			before := everything(t, g.s)
			for range 2 {
				a := g.v.lands(g.v.post(to.action, to.values))
				if a.status != http.StatusNotFound || !notInTheInbox.MatchString(a.words) {
					t.Errorf("ACT-AC38 pressed for a message that is %s: %d, %q, want 404 and that it is not in the inbox", name, a.status, a.words)
				}
			}
			g.settled()
			if after := everything(t, g.s); after != before {
				t.Errorf("ACT-AC38 pressed for a message that is %s the data changed from\n%s\nto\n%s", name, before, after)
			}
			g.got("ACT-AC38 pressed for a message that is "+name, "elif@example.com", 0)
			if name == "deleted" {
				return
			}
			// "Not spam" does not make up for the press: whoever wants the email sent says so then.
			if a := g.v.post("/admin/quarantine/"+id+"/restore", url.Values{}); a.status != http.StatusSeeOther {
				t.Fatalf("\"Not spam\" is answered %d", a.status)
			}
			g.settled()
			g.startsAgain()
			g.got("ACT-AC38 back in the inbox, by itself", "elif@example.com", 0)
			g.sendsAgain("ACT-AC38", "Elif")
			g.got("ACT-AC38 back in the inbox, sent again", "elif@example.com", 1)
		})
	}
}
