package main

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// "Who got it", and "Send again" on a line of it (T42 of phase 4), on an install. What a plan and the
// emails of a day and a month say there is in hosted_freebie_email_test.go.

const nobodyYet = "Nobody yet"

// ago has what a message was given be given so many days earlier.
func (g *giving) ago(message string, days int) {
	g.t.Helper()
	for _, one := range []string{"UPDATE submissions SET created_at = datetime(created_at, ?) WHERE id = ?", "UPDATE gifts SET until = datetime(until, ?) WHERE submission_id = ?"} {
		if _, err := g.s.DB().Exec(one, fmt.Sprintf("-%d days", days), message); err != nil {
			g.t.Fatal(err)
		}
	}
}

// isAt says whether a line names a minute between two moments.
func isAt(when string, from, to time.Time) bool {
	for at := from.Add(-time.Minute); !at.After(to.Add(time.Minute)); at = at.Add(time.Minute) {
		if when == atHour(at) {
			return true
		}
	}
	return false
}

func TestNobodyGotItYet(t *testing.T) { // ACT-AC38, form.recipients.none
	t.Parallel()
	g := newGiving(t)
	settings := must(t, g.v.get(itsFreebie), http.StatusOK)
	if got := hrefs(settings, "Who got it"); !slices.Equal(got, []string{whoGotIt}) {
		t.Errorf("ACT-AC38 \"Who got it\" of the freebie leads to %q, want %q", got, whoGotIt)
	}
	held(t, g.s, "f1", "held", time.Hour, map[string]string{"name": "Priya Nair", "email": "priya@example.com"})
	page, lines := g.whoGot()
	for _, words := range []string{"Who got it", "Price list 2027.pdf", nobodyYet, "People who fill in the form show here with the time they got it."} {
		if !strings.Contains(mainOf(page).words, words) {
			t.Errorf("ACT-AC38 the page does not say %q: %q", words, mainOf(page).words)
		}
	}
	if len(lines) != 0 || strings.Contains(page.words, "Priya") || page.buttonOf(sendItAgain) != nil {
		t.Errorf("ACT-AC38 nobody got it, and the page has %d lines: %q", len(lines), mainOf(page).words)
	}
	if got := hrefs(page, "Freebie"); !slices.Contains(got, itsFreebie) {
		t.Errorf("ACT-AC38 the way back leads to %q, want %q", got, itsFreebie)
	}
	aForm(t, g.s, "f2", "Contact")
	if a := must(t, g.v.get("/admin/forms/f2/freebie/recipients"), http.StatusOK); !strings.Contains(a.words, nobodyYet) {
		t.Errorf("ACT-AC38 of a form that gives nothing the page says %q", mainOf(a).words)
	}
	if a := g.v.get("/admin/forms/none/freebie/recipients"); a.status != http.StatusNotFound {
		t.Errorf("ACT-AC38 of no form the page is %d, want 404", a.status)
	}
	if a := newVisitor(t, g.r).get(whoGotIt); !strings.HasPrefix(a.to, "/admin/login") {
		t.Errorf("ACT-AC38 somebody who is not signed in is answered %d to %q", a.status, a.to)
	}
}

// TestWhoGotItIsReachedOnceTheFreebieIsRemoved: the list is kept, so the page that gives nothing leads
// there, but only where it has somebody.
func TestWhoGotItIsReachedOnceTheFreebieIsRemoved(t *testing.T) { // ACT-AC38
	t.Parallel()
	g := newGiving(t)
	aForm(t, g.s, "f2", "Contact")
	leads := func(when, page string, want ...string) {
		t.Helper()
		a := must(t, g.v.get(page), http.StatusOK)
		if len(hrefs(a, "Add a freebie")) != 1 {
			t.Fatalf("ACT-AC38 %s the page is not the one that gives nothing: %q", when, mainOf(a).words)
		}
		if got := hrefs(a, "Who got it"); !slices.Equal(got, want) {
			t.Errorf("ACT-AC38 %s \"Who got it\" leads to %q, want %q", when, got, want)
		}
	}
	g.asks("Elif Demir", "elif@example.com")
	if err := g.s.RemoveFreebie("f1"); err != nil {
		t.Fatal(err)
	}
	leads("with the freebie removed", itsFreebie, whoGotIt)
	_, lines := g.whoGot()
	lineFor(t, "ACT-AC38 with the freebie removed", lines, "Elif Demir")
	leads("of another form, which gave nobody anything,", "/admin/forms/f2/freebie")
	g.sql("PRAGMA foreign_keys = ON", "DELETE FROM submissions")
	leads("with the messages deleted", itsFreebie)
}

// TestWhoGotItSaysWhenAndHow: a line for each person, the latest first, with the latest time.
func TestWhoGotItSaysWhenAndHow(t *testing.T) { // ACT-AC38, form.recipients.filled, .failed
	t.Parallel()
	g := newGiving(t)
	began := time.Now()
	for n, one := range []struct {
		name, address string
		days          int
	}{
		{"Elif", "elif@example.com", 9}, {"Priya Nair", "priya@example.com", 8}, {"Elif D.", "Elif+x@example.com", 7}, {"E. Demir", "elif@Example.com", 6}, {"Jane Doe", "jane@example.com", 5},
	} {
		id := g.asks(one.name, one.address)
		g.ago(id, one.days)
		if n == 0 {
			g.sql("UPDATE runs SET ended_at = datetime(ended_at, '-9 days')")
		}
	}
	const markup = `<img src=x onerror=alert(1)><b>Dora</b>`
	g.ago(g.asks(markup, "dora@example.com"), 4)
	g.mailSays("550 no such mailbox")
	g.ago(g.asks("Hannah Lee", "hannah@example.cmo"), 3)
	g.mailSays("")
	g.ago(g.sends(map[string][]string{"name": {"Marc"}, "message": {"no address"}}), 2)
	g.ago(g.sends(map[string][]string{"message": {"no name and no address"}}), 1)
	g.asks("Elif Demir", "elif@example.com")

	page, lines := g.whoGot()
	order := []struct{ who, how string }{
		{"Elif Demir", "page email"}, {"No address", "page"}, {"Marc", "page"}, {"Hannah Lee", ""}, {markup, "page email"}, {"Jane Doe", "page email"}, {"Priya Nair", "page email"},
	}
	if len(lines) != len(order) {
		t.Fatalf("ACT-AC38 the page has %d lines, want %d: %q", len(lines), len(order), mainOf(page).words)
	}
	for i, want := range order {
		one := lines[i]
		if !strings.Contains(one.person, want.who) {
			t.Errorf("ACT-AC38 line %d is of %q, want %q", i+1, one.person, want.who)
		}
		if want.how != "" && (one.how != want.how || one.again != nil) {
			t.Errorf("ACT-AC38 the line of %s reads %q (a button: %v), want %q alone", want.who, one.how, one.again != nil, want.how)
		}
		off := time.Duration([]int{0, 1, 2, 3, 4, 5, 8}[i]) * -24 * time.Hour
		if !isAt(one.when, began.Add(off), time.Now().Add(off)) {
			t.Errorf("ACT-AC38 the line of %s says %q, want the time it was given last, as in %q", want.who, one.when, atHour(began.Add(off)))
		}
	}
	if marc := lines[2]; !strings.Contains(marc.person, "No address") {
		t.Errorf("ACT-AC38 who left no address reads %q, want \"No address\"", marc.person)
	}
	if !strings.Contains(lines[0].person, "elif@example.com") || strings.Contains(mainOf(page).words, "Elif D.") {
		t.Errorf("ACT-AC38 who asked four times reads %q, want the name and address that were typed last", lines[0].person)
	}
	if hannah := lines[3]; !strings.HasPrefix(hannah.how, "page") || !strings.Contains(hannah.how, "email failed") || hannah.again == nil {
		t.Errorf("ACT-AC38 whose email failed reads %q (a button: %v), want \"page\", \"email failed\" and %q", hannah.how, hannah.again != nil, sendItAgain)
	}
	for _, el := range mainOf(page).elements {
		if el.name == "img" || el.name == "b" || el.attr("onerror") != "" {
			t.Errorf("ACT-AC38 a typed name is markup on the page: <%s>", el.name)
		}
	}
	for _, head := range []string{"Person", "When", "How"} {
		if !strings.Contains(mainOf(page).words, head) {
			t.Errorf("ACT-AC38 no column is called %q", head)
		}
	}
	if page.header.Get("Cache-Control") != g.v.get("/admin/forms/f1").header.Get("Cache-Control") {
		t.Error("ACT-AC38 the list of people is kept by a browser as no other page of a form is")
	}
	var keys []string
	rows, err := g.s.DB().Query("SELECT key FROM gifts")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, key)
	}
	for _, key := range keys {
		if strings.Contains(page.body, key) {
			t.Error("ACT-AC38 the page has the key of somebody's freebie")
		}
	}

	// A message that is deleted, or spam now, takes its line with it; a freebie that is removed takes none.
	g.sql("PRAGMA foreign_keys = ON", "DELETE FROM submissions WHERE data LIKE '%jane@%'")
	g.isSpam(value(t, g.s.DB(), "SELECT id FROM submissions WHERE data LIKE '%priya@%'"))
	if err := g.s.RemoveFreebie("f1"); err != nil {
		t.Fatal(err)
	}
	if _, lines = g.whoGot(); len(lines) != len(order)-2 {
		t.Errorf("ACT-AC38 with one message deleted, one that is spam and the freebie removed the page has %d lines, want %d", len(lines), len(order)-2)
	}
}

// TestALineIsWhatAllOfAPersonsMessagesCameTo: who has it by email is not said to have none.
func TestALineIsWhatAllOfAPersonsMessagesCameTo(t *testing.T) { // ACT-AC38, E30
	t.Parallel()
	for name, tc := range map[string]struct {
		says  []string // what the mail server says to each email
		fails bool
	}{
		"sent, then asked again":           {[]string{"", "550 no"}, false},
		"failed, then sent":                {[]string{"550 no", ""}, false},
		"failed, and failed again":         {[]string{"550 no", "550 no"}, true},
		"failed, sent, and asked a third":  {[]string{"550 no", "", "550 no"}, false},
		"failed twice, and sent the third": {[]string{"550 no", "550 no", ""}, false},
	} {
		g := newGiving(t)
		for n, says := range tc.says {
			g.mailSays(says)
			g.asks("Elif", sameAddress[n])
		}
		_, lines := g.whoGot()
		one := lineFor(t, "ACT-AC38 "+name, lines, "Elif")
		if len(lines) != 1 || tc.fails != (one.again != nil) || tc.fails != strings.Contains(one.how, "email failed") || !tc.fails && one.how != "page email" {
			t.Errorf("ACT-AC38 %s: %d lines, the first %q (a button: %v), want a failed email: %v", name, len(lines), one.how, one.again != nil, tc.fails)
		}
	}
}

// TestWhoHasItNoMoreReadsSo: the second email was left out for the first, whose message was deleted before
// it went.
func TestWhoHasItNoMoreReadsSo(t *testing.T) { // ACT-AC36, ACT-AC38
	t.Parallel()
	g := newGiving(t)
	g.mailSays("451 try again later")
	first := g.asks("Elif", "elif@example.com")
	g.asks("Elif", "elif@example.com")
	g.mailSays("")
	g.sql("PRAGMA foreign_keys = ON", "DELETE FROM submissions WHERE id = '"+first+"'")
	_, lines := g.whoGot()
	one := lineFor(t, "ACT-AC38", lines, "Elif")
	if one.again == nil || !regexp.MustCompile(`(?i)\b(?:freebie|email) not sent\b`).MatchString(one.how) || strings.Contains(one.how, "already") {
		t.Errorf("ACT-AC38 the line reads %q (a button: %v), want that it was not sent, with a button and not that they have it", one.how, one.again != nil)
	}
	g.sendsAgain("ACT-AC38", "Elif")
	g.got("ACT-AC38", "elif@example.com", 1)
}

func TestSendAgainSendsOneEmailWithAKeyOfItsOwn(t *testing.T) { // ACT-AC38, E33
	t.Parallel()
	g := newGiving(t)
	g.asks("Elif Demir", "elif@example.com")
	g.asks("Priya", "priya@example.com")
	first := g.got("ACT-AC38", "elif@example.com", 1)[0]
	// The mail server took it, and could not hand it on.
	g.sql("UPDATE runs SET state = 'failed', why = 'tries', tries = 5, said = 'zz' WHERE submission_id = (SELECT submission_id FROM gifts WHERE email = 'elif@example.com')")
	g.gives(store.Freebie{Name: "Price list 2028.pdf"}, []byte("the prices of 2028"))
	a := g.sendsAgain("ACT-AC38", "Elif Demir")
	if a.status != http.StatusOK || a.path != whoGotIt || a.wentWrong() != "" {
		t.Errorf("ACT-AC38 %q leads to %s (%d, %q), want the list", sendItAgain, a.path, a.status, a.wentWrong())
	}
	both := g.got("ACT-AC38 pressed once,", "elif@example.com", 2)
	second := both[1]
	second.Says(t, "Hi Elif Demir,", "Download Price list 2028.pdf")
	_, old, _ := giftIn(t, "E33", first)
	_, anew, _ := giftIn(t, "E33", second)
	if old == anew {
		t.Error("E33 the second email has the key of the first, want a new one")
	}
	for which, e := range map[string]postbox.Email{"the first": first, "the second": second} {
		givesTheFile(t, g.r, "E33 "+which+" email", e, "Price list 2028.pdf", []byte("the prices of 2028"))
	}
	g.got("ACT-AC38 nobody else gets one:", "priya@example.com", 1)
	_, lines := g.whoGot()
	if one := lineFor(t, "ACT-AC38", lines, "Elif Demir"); one.how != "page email" || one.again != nil {
		t.Errorf("ACT-AC38 once it is sent the line reads %q (a button: %v)", one.how, one.again != nil)
	}
	g.startsAgain()
	g.got("ACT-AC38 after the next start,", "elif@example.com", 2)
}

// TestSendAgainFailsAndMayBePressedAgain: each press is one try, and none follows by itself.
func TestSendAgainFailsAndMayBePressedAgain(t *testing.T) { // ACT-AC38
	t.Parallel()
	g := newGiving(t)
	g.mailSays("550 no such mailbox")
	g.asks("Hannah Lee", "hannah@example.com")
	for range 7 {
		g.sendsAgain("ACT-AC38", "Hannah Lee")
		g.startsAgain()
		_, lines := g.whoGot()
		lineFor(t, "ACT-AC38", lines, "Hannah Lee").isNotSent(t, "ACT-AC38", regexp.MustCompile(``))
	}
	g.mailSays("451 later")
	g.sendsAgain("ACT-AC38", "Hannah Lee")
	if n := value(t, g.s.DB(), "SELECT count(*) FROM runs WHERE state = 'waits'"); n != "0" {
		t.Errorf("ACT-AC38 after a press that failed %s emails are to be tried by themselves", n)
	}
	g.mailSays("")
	g.sendsAgain("ACT-AC38", "Hannah Lee")
	g.got("ACT-AC38", "hannah@example.com", 1)
}

// TestSendAgainPressedByTwoIsOneEmail: twice, from an old page, and while a try is under way.
func TestSendAgainPressedByTwoIsOneEmail(t *testing.T) { // ACT-AC38, E7
	t.Parallel()
	g := newGiving(t)
	g.mailSays("550 no such mailbox")
	g.asks("Elif", "elif@example.com")
	g.mailSays("")
	_, lines := g.whoGot()
	to := lineFor(t, "E7", lines, "Elif").again
	if to == nil {
		t.Fatalf("E7 the line has no %q: %q", sendItAgain, lines[0].words)
	}
	waits := g.mailWaits()
	people := []*visitor{g.v, admin(t, g.r)}
	pages := make([]answer, 6)
	var all sync.WaitGroup
	for i := range pages {
		all.Go(func() { pages[i] = people[i%2].post(to.action, to.values) })
	}
	all.Wait()
	is := func(when string) {
		t.Helper()
		for i, a := range pages {
			if a = people[i%2].lands(a); a.status != http.StatusOK || a.wentWrong() != "" {
				t.Errorf("E7 press %d %s ends at %d, %q", i+1, when, a.status, a.wentWrong())
			}
		}
	}
	is("at once with the others")
	support.Comes(t, "the mail server to be asked", func() (any, bool) { return waits.came.Load(), waits.came.Load() > 0 })
	if _, lines = g.whoGot(); lines[0].again != nil {
		t.Errorf("E7 while it is being sent the line has a button: %q", lines[0].words)
	}
	pages = []answer{g.v.post(to.action, to.values)}
	is("while the try is under way")
	waits.letGo()
	g.settled()
	pages = []answer{g.v.post(to.action, to.values)}
	is("from the old page, once it was sent")
	g.settled()
	g.startsAgain()
	g.got("ACT-AC38 pressed eight times", "elif@example.com", 1)
}

// TestSendAgainSaysWhyNothingIsSent, and the button stays. The plan, the month and the day are the
// hosted service's.
func TestSendAgainSaysWhyNothingIsSent(t *testing.T) { // ACT-AC38, E11
	t.Parallel()
	for name, tc := range map[string]struct {
		then func(g *giving)
		why  *regexp.Regexp
	}{
		"the freebie is gone": {func(g *giving) {
			if err := g.s.RemoveFreebie("f1"); err != nil {
				g.t.Fatal(err)
			}
		}, regexp.MustCompile(`(?i)no longer (?:given|there)`)},
		"another one is given": {func(g *giving) { g.anotherOne() }, regexp.MustCompile(`(?i)no longer (?:given|there)`)},
		"no mail server":       {func(g *giving) { g.withoutMail() }, regexp.MustCompile(`(?i)no mail server|email is not set up`)},
	} {
		g := newGiving(t)
		g.mailSays("550 no such mailbox")
		g.asks("Elif", "elif@example.com")
		g.mailSays("")
		tc.then(g)
		for range 2 {
			g.sendsAgain("ACT-AC38 "+name, "Elif")
			_, lines := g.whoGot()
			lineFor(t, "ACT-AC38 "+name, lines, "Elif").isNotSent(t, "ACT-AC38 "+name, tc.why)
		}
		g.got("ACT-AC38 "+name, "elif@example.com", 0)
	}
}

// TestOnlyALineOfThisFormIsSentAgain: what the button would send for another form, for a held message, for
// one without an address, or for one that has it is not done, and an address alone sends nothing.
func TestOnlyALineOfThisFormIsSentAgain(t *testing.T) { // ACT-AC38
	t.Parallel()
	g := newGiving(t)
	aForm(t, g.s, "f2", "Contact")
	givesFile(t, g.s, "f2", "terms.pdf", []byte("terms"))
	g.mailSays("550 no such mailbox")
	mine := g.asks("Elif", "elif@example.com")
	fillsIn(t, g.r, 1, "f2", chrome, "name=Theirs&email=theirs@example.com")
	theirs := value(t, g.s.DB(), "SELECT id FROM submissions WHERE form_id = 'f2'")
	g.settled()
	spam := g.asks("Spam", "spam@example.com")
	g.isSpam(spam)
	g.mailSays("")
	none := g.sends(map[string][]string{"message": {"hello"}})
	has := g.asks("Has", "has@example.com")
	_, lines := g.whoGot()
	to := lineFor(t, "ACT-AC38", lines, "Elif").again
	if to == nil || strings.Count(to.action, mine) != 1 {
		t.Fatalf("ACT-AC38 the button sends %+v, want an address with the message %s", to, mine)
	}
	for what, id := range map[string]string{"another form's": theirs, "a spam": spam, "one without an address": none, "one who has it": has, "none": "none", "markup": "%3Cb%3E", "every one": "%25"} {
		a := g.v.post(strings.Replace(to.action, mine, id, 1), to.values)
		if a.status >= 500 || a.status == http.StatusOK || strings.Contains(strings.ToLower(g.v.lands(a).words), "sent again") {
			t.Errorf("ACT-AC38 the button with %s message is answered %d to %q", what, a.status, a.to)
		}
	}
	if a := g.v.get(to.action); a.status != http.StatusNotFound && a.status != http.StatusMethodNotAllowed {
		t.Errorf("ACT-AC38 the address of the button, only opened, is %d to %q", a.status, a.to)
	}
	if a := newVisitor(t, g.r).post(to.action, to.values); a.status == http.StatusOK || strings.Contains(a.to, "recipients") {
		t.Errorf("ACT-AC38 somebody who is not signed in is answered %d to %q", a.status, a.to)
	}
	g.settled()
	if got := g.box.Got(); len(got) != 1 {
		t.Errorf("ACT-AC38 %d emails went out, want the one to has@example.com", len(got))
	}
}

// TestAListThatCanNotBeReadIsNotSaidToBeEmpty, and a press that could not be noted sends nothing.
func TestAListThatCanNotBeReadIsNotSaidToBeEmpty(t *testing.T) { // ACT-AC38
	t.Parallel()
	g := newGiving(t)
	g.mailSays("550 no such mailbox")
	g.asks("Elif", "elif@example.com")
	g.mailSays("")
	_, lines := g.whoGot()
	to := lineFor(t, "ACT-AC38", lines, "Elif").again
	if to == nil {
		t.Fatal("ACT-AC38 the line has no button")
	}
	watchQueries(t, g.s).eachRefused(g.v, func() answer { return g.v.get(whoGotIt) }, func(where string, a answer) {
		if strings.Contains(a.words, nobodyYet) || a.status == http.StatusNotFound || a.status == http.StatusOK && (len(linesOn(a)) != 1 || linesOn(a)[0].again == nil) {
			t.Errorf("ACT-AC38 %s: %d %q, want the line, or that something went wrong", where, a.status, mainOf(a).words)
		}
	})
	g.sql("CREATE TRIGGER zz_full BEFORE UPDATE ON runs BEGIN SELECT RAISE(ABORT, 'zz-disk'); END")
	a := g.v.post(to.action, to.values)
	wrong := a.wentWrong()
	a = g.v.lands(a)
	g.sql("DROP TRIGGER zz_full")
	if wrong == "" || strings.Contains(a.words, "zz-disk") {
		t.Errorf("ACT-AC38 a press that could not be noted is answered %d %q", a.status, mainOf(a).words)
	}
	g.startsAgain()
	g.got("ACT-AC38 a press that could not be noted", "elif@example.com", 0)
}

// TestALongListIsShownInPages, each person on one of them.
func TestALongListIsShownInPages(t *testing.T) { // ACT-AC38
	t.Parallel()
	g := newGiving(t)
	const people = 130
	for n := range people {
		g.asks(fmt.Sprintf("Person %03d", n), fmt.Sprintf("p%03d@example.com", n%people))
	}
	g.asks("Person 000", "P000@example.com")
	seen := map[string]int{}
	for page := 1; page <= people; page++ {
		a := must(t, g.v.get(fmt.Sprint(whoGotIt, "?page=", page)), http.StatusOK)
		lines := linesOn(a)
		if page == 1 && !strings.Contains(a.body, whoGotIt+"?page=2") {
			t.Error("ACT-AC38 the first page does not lead to the second")
		}
		if page == 1 && (len(lines) == 0 || len(lines) > 100 || !strings.Contains(lines[0].person, "Person 000")) {
			t.Fatalf("ACT-AC38 the first page of %d people has %d lines", people, len(lines))
		}
		was := len(seen)
		for _, one := range lines {
			seen[regexp.MustCompile(`Person \d+`).FindString(one.person)]++
		}
		if len(seen) == was || len(seen) == people {
			break
		}
	}
	if len(seen) != people {
		t.Errorf("ACT-AC38 the pages name %d people, want %d", len(seen), people)
	}
	for who, n := range seen {
		if n != 1 {
			t.Errorf("ACT-AC38 %s stands on %d lines", who, n)
		}
	}
}

// TestACopyThatIsPutBackSendsNothing: what waited in it is listed as not sent, with "Send again".
func TestACopyThatIsPutBackSendsNothing(t *testing.T) { // ACT-R18, E44
	t.Parallel()
	g := newGiving(t)
	g.asks("Priya", "priya@example.com")
	g.mailSays("451 try again later")
	id := g.asks("Elif", "elif@example.com")
	if is := g.stands(id, 1); is != "waits 1" {
		t.Fatalf("ACT-R18 the email is %q before the copy is made, so this shows nothing", is)
	}
	copied := must(t, g.v.get("/admin/backups/export"), http.StatusOK)
	g.mailSays("")

	there := newGiving(t)
	kind, body := uploadOf(t, []byte(copied.body))
	if a := there.v.saves(putBackAt, kind, body); a.status != http.StatusFound {
		t.Fatalf("ACT-R18 the copy is not put back: %d %q", a.status, a.words)
	}
	there.startsAgain()
	there.startsAgain()
	if n := len(there.box.Got()); n != 0 {
		t.Fatalf("E44 %d emails went out by a restore", n)
	}
	_, lines := there.whoGot()
	lineFor(t, "ACT-R18", lines, "Elif").isNotSent(t, "ACT-R18", regexp.MustCompile(`(?i)backup`))
	if one := lineFor(t, "ACT-R18", lines, "Priya"); one.how != "page email" || one.again != nil {
		t.Errorf("ACT-R18 who had it before the copy reads %q", one.how)
	}
	if says := there.says(id); !strings.Contains(strings.ToLower(says), "backup") {
		t.Errorf("ACT-R18 the message says of the freebie %q, want that it was waiting when a backup was restored", says)
	}
	there.sendsAgain("ACT-R18", "Elif")
	e := there.got("ACT-R18 sent again", "elif@example.com", 1)[0]
	givesTheFile(t, there.r, "ACT-R18", e, "Price list 2027.pdf", priceList)
}

// TestTheLogHasNoKeyOfAnEmail, also where the mail server quotes the email back, and neither has the page
// or the message.
func TestTheLogHasNoKeyOfAnEmail(t *testing.T) { // ACT-AC34, ACT-AC38, ORG-AC34
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	logged := ownprocess.LogOf(t)
	f := newFollowed(t)
	f.box = postbox.Open(t, &postbox.Box{Answer: func(m postbox.Mail) string {
		if key := aKeyIn(m); key != "" {
			return "550 refused for " + site + "/f/f1/thanks/" + key + " and " + key
		}
		return "550 refused"
	}})
	g := &giving{followed: f}
	g.gives(store.Freebie{Name: "zz-list.pdf"}, priceList)
	g.startsAgain()
	id := g.asks("zz-elif", "zz-elif@example.com")
	g.sendsAgain("ORG-AC34", "zz-elif")
	page, _ := g.whoGot()
	all := map[string]string{"the log": logged.String(), "the page": page.body, "the message": g.v.get(g.at(id)).body}
	var refused []string
	rows, err := g.s.DB().Query("SELECT said FROM runs")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var said string
		if err := rows.Scan(&said); err != nil {
			t.Fatal(err)
		}
		refused = append(refused, said)
	}
	all["what is kept of the tries"] = strings.Join(refused, "\n")
	aKey := regexp.MustCompile(`/thanks/[A-Za-z0-9_-]{22,}| for [A-Za-z0-9_-]{22,}| and [A-Za-z0-9_-]{22,}`)
	for where, text := range all {
		if key := aKey.FindString(text); key != "" {
			t.Errorf("ORG-AC34 %s has a key of the freebie: %q", where, key)
		}
	}
	for _, never := range []string{"zz-elif", "zz-list"} {
		if strings.Contains(all["the log"], never) {
			t.Errorf("ORG-AC34 the log has %q: %.600q", never, all["the log"])
		}
	}
	if !strings.Contains(all["the page"], "email failed") {
		t.Error("ORG-AC34 no email failed, so this shows nothing")
	}
}

// aKeyIn is the key in an email as it is sent, "" where there is none.
func aKeyIn(m postbox.Mail) string {
	e, err := postbox.Read(m.Raw)
	if err != nil {
		return ""
	}
	for _, to := range e.Page.Links() {
		if m := aGift.FindStringSubmatch(to); m != nil {
			return m[2]
		}
	}
	return ""
}
