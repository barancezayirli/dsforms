package main

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/usage/usagetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The number of an account (T69 of phase 6; LCH-R6, LCH-R7, E15, E17): that of the visit from which somebody signed up, so that
// OpenPanel sees the way from a page to a plan, and else one by chance. Whoever signs up without wanting to be counted has none.
// The clock of these is at noon, so that no day ends by itself.

// signedUpAs is the number with which the last sign-up was told.
func (c *counting) signedUpAs(v *visitor, email string) string {
	c.t.Helper()
	before := len(c.steps())
	v.confirms(c.signsUpAt(v, email), "Confirm", hers)
	all := c.steps()
	if len(all) != before+1 || all[before].Name != signedUp {
		c.t.Fatalf("E15 %s signed up, and OpenPanel was told %q", email, namesOfSteps(all[before:]))
	}
	return all[before].Number
}

// lastVisit is the number of the visit that came last.
func (c *counting) lastVisit() string {
	c.t.Helper()
	all := c.visits()
	if len(all) == 0 {
		c.t.Fatal("E14 no visit was counted")
	}
	return all[len(all)-1].Number
}

// TestEveryLaterStepHasTheNumberOfTheVisit, on another day, from another computer, and after a start.
func TestEveryLaterStepHasTheNumberOfTheVisit(t *testing.T) { // LCH-R6, LCH-AC6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	visit := c.lastVisit()
	c.passes(5 * 24 * time.Hour)
	c.startsAgain(c.asBefore)
	elsewhere := c.someone()
	elsewhere.jar, elsewhere.root = v.jar, v.root
	must(t, elsewhere.get("/pricing"), http.StatusOK)
	if c.lastVisit() == visit {
		t.Error("E14 another computer on another day has the number of the first visit")
	}
	form := c.makesForm(elsewhere, "Quotes")
	c.isWritten(form, 1)
	c.buys(elsewhere, "small")
	haveOneNumber(t, "E15", c.areTold("E15", "five days later", signedUp, firstForm, firstOne, "plan_started Small"), visit)
	c.mayAllBeSent()
}

// TestANumberIsOfOneAccount: whoever signs up with a number that is taken, without a visit or on the day after it gets one
// by chance, which is no visitor's.
func TestANumberIsOfOneAccount(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	seen := map[string]string{}
	isNew := func(who, number string) {
		t.Helper()
		if other := seen[number]; other != "" || number == "" {
			t.Errorf("E15 %s has the number %q, which is that of %s", who, number, other)
		}
		seen[number] = who
	}

	first := c.someoneAt("10.77.1.7", aPhone)
	must(t, first.get("/pricing"), http.StatusOK)
	visit := c.lastVisit()
	if got := c.signedUpAs(first, "one@people.example"); got != visit {
		t.Errorf("E15 the first account from there has the number %q, want that of the visit, %q", got, visit)
	}
	isNew("the first account", visit)

	// The next desk has the same address, once it is cut, and the same browser.
	second := c.someoneAt("10.77.1.8", aPhone)
	must(t, second.get("/pricing"), http.StatusOK)
	if got := c.lastVisit(); got != visit {
		t.Fatalf("E14 the next desk has another number, so this tests nothing")
	}
	isNew("the second account from there", c.signedUpAs(second, "two@people.example"))
	isNew("the third account from there", c.signedUpAs(c.someoneAt("10.77.1.9", aPhone), "three@people.example"))

	// No page of the website was opened that day.
	none, another := c.someoneAt("10.77.2.7", aPhone), c.someoneAt("10.77.3.7", aPhone)
	isNew("an account without a visit", c.signedUpAs(none, "four@people.example"))
	isNew("another one without a visit", c.signedUpAs(another, "five@people.example"))
	must(t, none.get("/pricing"), http.StatusOK)
	isNew("the visit that came after its account", c.lastVisit())

	// The day of the visit is over.
	late := c.someoneAt("10.77.4.7", aPhone)
	c.itIs(time.Date(2027, time.March, 20, 23, 59, 50, 0, time.UTC))
	must(t, late.get("/pricing"), http.StatusOK)
	isNew("a visit before midnight", c.lastVisit())
	c.itIs(time.Date(2027, time.March, 21, 0, 0, 10, 0, time.UTC))
	isNew("the account after midnight", c.signedUpAs(late, "six@people.example"))
	c.mayAllBeSent()
}

// TestANumberByChanceStaysWithItsAccount: whoever opened no page of the website before is one person all the same.
func TestANumberByChanceStaysWithItsAccount(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.someone()
	v = c.goesIn(v, olive, c.signsUpAt(v, olive))
	form := c.makesForm(v, "Quotes")
	c.settled()
	c.startsAgain(c.asBefore)
	c.isWritten(form, 1)
	haveOneNumber(t, "E15", c.areTold("E15", "without a visit", signedUp, firstForm, firstOne), "")
}

// TestAnInvitedAccountHasANumberByChance, also where they were on the website that day: whoever invited them is a customer.
func TestAnInvitedAccountHasANumberByChance(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	link := c.invited(c.letters, v, percy, "member")
	guest := c.someone()
	must(t, guest.get("/pricing"), http.StatusOK)
	visit := c.lastVisit()
	guest.lands(guest.joinsBy(guest.opens(link)))
	if all := c.areTold("E15", "once they joined", signedUp, signedUp); len(all) == 2 && (all[1].Number == visit || all[1].Number == all[0].Number) {
		t.Errorf("E15 the invited account has the number %q, which is that of a visit or of who invited", all[1].Number)
	}
	c.mayAllBeSent()
}

// TestASecondSignUpInThePlaceOfOneThatWasNeverConfirmed: the account is of whoever confirms it, with what they said.
func TestASecondSignUpInThePlaceOfOneThatWasNeverConfirmed(t *testing.T) { // LCH-R6, LCH-R7, E15, E17
	t.Parallel()
	c := thatCounts(t)
	asks, first, last := c.someone("DNT", "1"), c.someone(), c.someone()
	c.signsUpAt(asks, olive)
	must(t, first.get("/pricing"), http.StatusOK)
	c.signsUpAt(first, olive)
	must(t, last.get("/pricing"), http.StatusOK)
	visit := c.lastVisit()
	if got := c.signedUpAs(last, olive); got != visit {
		t.Errorf("E15 the account has the number %q, want that of who signed up last, %q", got, visit)
	}
	// And the other way about.
	c.signsUpAt(first, percy)
	before := len(c.steps())
	asks.confirms(c.signsUpAt(asks, percy), "Confirm", hers)
	if all := c.steps(); len(all) != before {
		t.Errorf("E17 who signed up last asked not to be counted, and there is %v", all[before:])
	}
}

// ---- who has none ----

// TestWhoeverSignsUpUncountedIsNeverCounted: nothing of the account or of its organization is told, whatever browser it is used
// with later.
func TestWhoeverSignsUpUncountedIsNeverCounted(t *testing.T) { // LCH-R7, E17
	t.Parallel()
	for what, does := range map[string]func(c *counting) *visitor{
		"asks not to be tracked":   func(c *counting) *visitor { return c.someone("DNT", "1") },
		"says so to every website": func(c *counting) *visitor { return c.someone("Sec-GPC", "1") },
		"pressed the button":       func(c *counting) *visitor { v := c.someone(); c.pressesDontCount(v); return v },
		"is a crawler": func(c *counting) *visitor {
			return c.someone("User-Agent", "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)")
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := thatCounts(t)
			v := c.comesIn(does(c), olive)
			c.startsAgain(c.asBefore)
			plain := c.someone() // the same person, in a browser that says nothing
			plain.jar, plain.root = v.jar, v.root
			if what == "pressed the button" { // whose cookie is in the jar
				plain = c.someone()
				plain.lands(plain.signsIn(olive, hers))
				plain.root = v.root
			}
			form := c.makesForm(plain, "Quotes")
			c.isWritten(form, 1)
			c.buys(plain, "small")
			c.upgrades(plain, "big")
			c.cancels(plain)
			c.goesTo(utc(time.April, 1, 12, 0))
			c.areTold("E17", "of somebody who "+what)
			for _, one := range c.visits() {
				t.Errorf("E17 of somebody who %s there is %s", what, one)
			}
		})
	}
}

// TestAnInviteTakenUpUncountedIsNotCounted, and whoever sent it still is.
func TestAnInviteTakenUpUncountedIsNotCounted(t *testing.T) { // LCH-R7, E17
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	guest := c.someone("Sec-GPC", "1")
	guest.lands(guest.joinsBy(guest.opens(c.invited(c.letters, v, percy, "admin"))))
	c.makesForm(v, "Quotes")
	c.areTold("E17", "with a guest who is not to be counted", signedUp, firstForm)
}

// TestWhoeverSaidNoBeforeAnythingWasCountedIsNotCountedLater: the service gets its OpenPanel after the sign-up.
func TestWhoeverSaidNoBeforeAnythingWasCountedIsNotCountedLater(t *testing.T) { // LCH-R7, E16, E17
	t.Parallel()
	off := func(d *hostedDeps) {
		d.cfg.Hosted.OpenPanelURL, d.cfg.Hosted.OpenPanelID, d.cfg.Hosted.OpenPanelSecret = "", "", ""
	}
	c := thatCounts(t, off)
	no := c.goesIn(c.someone("DNT", "1"), olive, c.signsUpAt(c.someone("DNT", "1"), olive))
	yes := c.goesIn(c.someone(), percy, c.signsUpAt(c.someone(), percy))
	if n := c.panel.Connections(); n != 0 {
		t.Fatalf("E16 without its settings OpenPanel was asked %d times", n)
	}
	c.startsAgain(c.asBefore)
	c.makesForm(no, "Quotes")
	c.areTold("E17", "of who said no before")
	c.makesForm(yes, "Quotes")
	c.areTold("E15", "of who did not", firstForm)
}

// stopsCounting does what the guide says to whoever runs the service, for the account of this address: the statement with
// "refused" in it, tried as it stands there.
func (c *counting) stopsCounting(email string) {
	c.t.Helper()
	const inTheGuide = "ada@people.example"
	for _, m := range regexp.MustCompile("(?s)\n\x60\x60\x60sql\n(.*?)\n\x60\x60\x60").FindAllStringSubmatch(contentOf(c.t, "docs/hosted.md"), -1) {
		if strings.Contains(m[1], "counted_accounts") && strings.Contains(m[1], "refused") && strings.Contains(m[1], inTheGuide) {
			_, err := c.main.DB().Exec(strings.ReplaceAll(m[1], inTheGuide, email))
			c.must(err)
			return
		}
	}
	c.t.Fatalf("E17 docs/hosted.md has no statement that stops counting the account of %s", inTheGuide)
}

// TestWhoeverSaysNoLaterIsCountedNoMore: they write to whoever runs the service, who does what the guide says. The service goes
// on meanwhile, and everybody else is counted.
func TestWhoeverSaysNoLaterIsCountedNoMore(t *testing.T) { // LCH-R7, E17
	t.Parallel()
	for what, before := range map[string]bool{"who was counted until then": false, "from before anything was counted": true} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := thatCounts(t)
			other := c.comesIn(c.someone(), percy)
			theirs := c.acme
			v := c.comesIn(c.someone(), olive)
			if before {
				for _, table := range []string{"counted_accounts", "counted_organizations"} {
					_, err := c.main.DB().Exec("DELETE FROM " + table)
					c.must(err)
				}
			}
			c.panelForgets()
			c.stopsCounting(olive)
			c.stopsCounting(olive) // twice is as good as once
			c.isWritten(c.makesForm(v, "Quotes"), 1)
			c.buys(v, "small")
			c.startsAgain(c.asBefore)
			c.upgrades(v, "big")
			c.cancels(v)
			c.goesTo(utc(time.April, 5, 12, 0))
			c.areTold("E17", "of an account "+what, []string{}...)
			c.acme = theirs
			c.makesForm(other, "Tours")
			c.areTold("E15", "of another account", firstForm)
		})
	}
}

// ---- where it is kept ----

// foldersWith are the files of a folder that have these words in them.
func foldersWith(t *testing.T, dir, words string) (in []string) {
	t.Helper()
	if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if strings.Contains(string(raw), words) {
			in = append(in, filepath.Base(path))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return in
}

// isKept says whether the number is in the main database, in any column of any table.
func (c *counting) isKept(number string) bool {
	c.t.Helper()
	db := c.main.DB()
	for _, table := range strings.Split(value(c.t, db, "SELECT group_concat(name) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'"), ",") {
		columns := value(c.t, db, "SELECT group_concat('coalesce(CAST(\"' || name || '\" AS TEXT), '''')', ' || ') FROM pragma_table_info(?)", table)
		if n := value(c.t, db, `SELECT count(*) FROM "`+table+`" WHERE instr(`+columns+`, ?) > 0`, number); n != "0" {
			return true
		}
	}
	return false
}

// TestADeletedAccountTakesItsNumberWithIt, and nothing is told of its organization any more.
func TestADeletedAccountTakesItsNumberWithIt(t *testing.T) { // LCH-R7, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	number := haveOneNumber(t, "E15", c.areTold("E15", "at first", signedUp), c.lastVisit())
	if !c.isKept(number) {
		t.Fatal("E15 the number is not kept with the account, so this tests nothing")
	}
	guest := c.someone()
	guest.lands(guest.joinsBy(guest.opens(c.invited(c.letters, v, percy, "admin"))))
	guest.root = v.root
	c.must(c.main.SetRole(c.acme, c.account(percy), "owner", c.ada.ID))
	v.deletes(hers)
	c.isGone("LCH-R7", olive)
	if c.isKept(number) {
		t.Error("LCH-R7 the account is deleted, and its number is still there")
	}
	c.makesForm(guest, "Quotes")
	all := c.areTold("LCH-R7", "with a form in the organization that they left", signedUp, signedUp)
	for _, one := range all[1:] {
		if one.Number == number {
			t.Errorf("LCH-R7 the number of a deleted account is sent again: %s", one)
		}
	}
	// Whoever signs up from there again is somebody new.
	c.passes(time.Minute)
	if got := c.signedUpAs(v, olive); got == "" {
		t.Error("E15 a new account of the same address has no number")
	}
}

// TestTheSecretOfTheDayIsNowhereOnTheDisk: whoever has a copy of the folder can't find out by trying whose number it is. The
// same visitor has another number in a service on such a copy, on the same day.
func TestTheSecretOfTheDayIsNowhereOnTheDisk(t *testing.T) { // LCH-R7, E14
	t.Parallel()
	c := thatCounts(t)
	must(t, c.someoneAt("10.66.1.7", aPhone).get("/"), http.StatusOK)
	number := c.lastVisit()
	c.settled()
	if in := foldersWith(t, c.dir, number); len(in) != 0 {
		t.Errorf("E14 the number of somebody who only looked at a page is in %v", in)
	}
	panel := usagetest.New(t)
	copied := c.onAFolderLike(c.dir, func(d *hostedDeps) { c.asBefore(d); tells(panel)(d) })
	must(t, newVisitor(t, headed{map[string]string{"X-Forwarded-For": "10.66.1.7", "User-Agent": aPhone}, copied}).get("/"), http.StatusOK)
	copied.settled()
	support.Comes(t, "the visit on the copy", func() (any, bool) { all := panel.All(); return all, len(all) > 0 })
	if got := panel.All()[0].Number; got == number || got == "" {
		t.Errorf("E14 on a copy of the folder the visitor has the number %q, and had %q", got, number)
	}
}

// TestNobodySeesANumber: it is of nobody's business on a page, in a list of an agent or in the file of an export.
func TestNobodySeesANumber(t *testing.T) { // LCH-R7
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	c.isWritten(c.makesForm(v, "Quotes"), 1)
	number := c.lastVisit()
	once := map[string]bool{}
	ids := regexp.MustCompile(`[0-9a-f-]{32,36}|\?.*`)
	pages, _ := eachPageOf(t, v, func(path string) bool {
		route := ids.ReplaceAllString(path, "*")
		first := !once[route] && strings.HasPrefix(path, v.root)
		once[route] = true
		return first
	}, func(path, _ string, a answer) {
		if strings.Contains(a.body, number) {
			t.Errorf("LCH-R7 %s shows the number of the account", path)
		}
	})
	if pages < 10 {
		t.Errorf("only %d pages were opened, so this tests little", pages)
	}
}

// ---- how it is kept ----

// commits counts what is written to the main database from now on.
func (c *counting) commits() *dbfail.Commits {
	c.t.Helper()
	c.settled()
	kept := dbfail.CommitsOf(c.t, filepath.Join(c.dir, "service.db"))
	c.main.DB().SetMaxIdleConns(0) // on connections that are opened from here on
	c.main.DB().SetMaxIdleConns(2)
	return kept
}

// TestASignUpIsWrittenTheSameWhetherTheAddressIsTakenOrNot: whoever has an account is told in an email alone, so nothing that
// takes time may be done for a free address only. It is held by what is written, whoever asks.
func TestASignUpIsWrittenTheSameWhetherTheAddressIsTakenOrNot(t *testing.T) { // ORG-AC34, LCH-R7
	t.Parallel()
	c := thatCounts(t)
	c.goesIn(c.someone(), olive, c.signsUpAt(c.someone(), olive))
	c.signsUpAt(c.someone(), percy) // who never confirms it
	kept := c.commits()
	for what, heads := range map[string][]string{"may be counted": nil, "asks not to be": {"DNT", "1"}} {
		writes := map[string]int{}
		for kind, email := range map[string]string{"free": "new-" + what[:3] + "@people.example", "taken": olive, "waiting": percy} {
			v := c.someone(heads...)
			must(t, v.get("/pricing"), http.StatusOK)
			c.settled()
			writes[kind] = kept.During(func() {
				v.signsUp(email, hers).saysAll(t, "ORG-AC34", checkMail)
				c.settled()
			})
		}
		if writes["taken"] < 1 || writes["free"] != writes["taken"] || writes["waiting"] != writes["taken"] {
			t.Errorf("ORG-AC34 of a visitor who %s a sign-up is so many writes, by its address: %v; want the same for each", what, writes)
		}
	}
}

// TestAnAccountAndItsNumberAreOneWrite: the program may end after any write of a sign-up. Whoever then has an account has the
// number of their visit too, or none where they said no.
func TestAnAccountAndItsNumberAreOneWrite(t *testing.T) { // LCH-R6, LCH-R7, E15, E17
	t.Parallel()
	for what, one := range map[string]struct {
		heads []string
		want  []string
	}{"may be counted": {nil, []string{signedUp}}, "asks not to be": {[]string{"DNT", "1"}, nil}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := thatCounts(t)
			v := c.someone(one.heads...)
			must(t, v.get("/pricing"), http.StatusOK)
			var visit string
			if one.want != nil {
				visit = c.lastVisit()
			}
			kept, n := c.commits(), 0
			kept.Refuse(func() bool { n++; return n > 1 }) // as if it had ended after the first
			v.signsUp(olive, hers).saysAll(t, "LCH-R6", checkMail)
			c.settled()
			kept.Refuse(nil)
			c.startsAgain(c.asBefore)
			c.goesIn(c.someone(), olive, linkAt(t, c.site, mailTo(t, c.letters, olive, 1)))
			haveOneNumber(t, "E15", c.areTold("E15", "of an account whose first write alone was kept, of a visitor who "+what, one.want...), visit)
		})
	}
}
