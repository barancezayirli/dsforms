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
func TestEveryLaterStepHasTheNumberOfTheVisit(t *testing.T) { // LCH-R6, E15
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
