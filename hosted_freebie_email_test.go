package main

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// The email that gives a freebie, on the hosted service (T42 of phase 4): the plan, the emails of a month,
// those that one address gets in a day, the 30 days of a key, and a copy that is put back. The rest is as
// on an install (freebie_email_test.go, freebie_recipients_test.go). Every number of a plan is made up.

// gifts is a service whose Acme has a form f1, "Quote request", that gives a file, and whose emails go to
// a box of the test. The box answers as says has it.
type gifts struct {
	*hosted
	box      *postbox.Box
	mu       sync.Mutex
	answer   string
	visitors int
}

func (g *gifts) says(answer string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.answer = answer
}

func givesByEmail(t *testing.T) *gifts {
	t.Helper()
	g := &gifts{}
	g.hosted, g.box = withMail(t, &postbox.Box{Answer: func(m postbox.Mail) string {
		g.mu.Lock()
		defer g.mu.Unlock()
		if strings.Contains(m.Raw, "News zz-") { // the letter that the folder owes
			return ""
		}
		return strings.ReplaceAll(g.answer, "KEY", aKeyIn(m)+" to "+m.To[0])
	}})
	yes := true
	g.allows(plan.Change{Freebie: &yes, Emails: number(500), Messages: number(500)})
	for id, form := range map[string]string{g.acme: "f1", g.box2(): "f9"} {
		g.addsForm(id, store.Form{ID: form, Name: "Quote request"})
		g.hosted.gives(id, form, "list.pdf", priceList)
	}
	g.letterIsOver()
	g.settled()
	return g
}

// box2 is the other organization, whose field has the name of the mail server here.
func (g *gifts) box2() string { return g.hosted.box }

// asksOn fills in a form as somebody new, and waits until what that begins is over.
func (g *gifts) asksOn(form, name, address string) (v *visitor, at string) {
	g.t.Helper()
	g.visitors++
	v, a := fillsIn(g.t, g, 100+g.visitors, form, chrome, typedBy(name, address).Encode())
	if a.status != http.StatusFound {
		g.t.Fatalf("the form %s answers %d", form, a.status)
	}
	g.settled()
	return v, a.to
}

// got are the emails of freebies that somebody has, and fails unless there are so many.
func (g *gifts) got(item, address string, want int) []postbox.Email {
	g.t.Helper()
	return gotBy(g.t, g.box, item, address, want)
}

// goesOn has the service look at everything, as each night, once so much time has passed.
func (g *gifts) goesOn(after time.Duration) {
	g.t.Helper()
	g.later(after)
	g.behind.Round(context.Background())
	g.settled()
}

// lines are those of "Who got it" of f1, as its owner sees them.
func (g *gifts) lines() []aLine {
	g.t.Helper()
	return g.linesFor(g.ada, g.acme, "f1")
}

func (g *gifts) linesFor(who access.User, id, form string) []aLine {
	g.t.Helper()
	owner := g.as(who, id)
	return linesOn(must(g.t, owner.get(owner.root+strings.Replace(whoGotIt, "f1", form, 1)), http.StatusOK))
}

// again presses "Send again" for a person of f1.
func (g *gifts) again(item, who string) {
	g.t.Helper()
	line := lineFor(g.t, item, g.lines(), who)
	if line.again == nil {
		g.t.Fatalf("%s the line of %s has no %q: %q", item, who, sendItAgain, line.words)
	}
	owner := g.as(g.ada, g.acme)
	page := owner.lands(owner.post(line.again.action, line.again.values))
	if page.status != http.StatusOK || page.path != owner.root+whoGotIt {
		g.t.Errorf("%s %q leads to %s (%d), want the list", item, sendItAgain, page.path, page.status)
	}
	g.settled()
}

// messageSays is what the page of the last message of an address says happened.
func (g *gifts) messageSays(address string) string {
	g.t.Helper()
	var id string
	g.in(g.acme, func(s *store.Store) {
		id = value(g.t, s.DB(), "SELECT submission_id FROM gifts WHERE email = ? ORDER BY rowid DESC LIMIT 1", address)
	})
	owner := g.as(g.ada, g.acme)
	return happenedOn(must(g.t, owner.get(owner.root+"/admin/forms/f1/submissions/"+id), http.StatusOK)).words
}

func TestTheEmailOfAnOrganizationNamesItAndTheForm(t *testing.T) { // ACT-AC34, E71, email.freebie.file
	t.Parallel()
	g := givesByEmail(t)
	g.asksOn("f1", "Elif", "elif@example.com")
	g.asksOn("f9", "Elif", "elif@example.com")
	all := g.got("ACT-AC34 of two organizations", "elif@example.com", 2)
	for n, name := range []string{acmeName, "Boxworks zz-box"} {
		e := all[n]
		e.Says(t, name, "Your freebie", "Hello Elif", "Download list.pdf", "You get this because you filled in Quote request")
		e.NeverSays(t, []string{"Boxworks zz-box", acmeName}[n], g.acme, g.box2())
		writesItOnce(t, "ACT-AC41 nobody switched the name off:", e, true)
		if top := topOf(e); top != name {
			t.Errorf("E71 at the top of the email of %s stands %q", name, top)
		}
		page := must(t, opensGift(t, g, "ACT-AC34", e), http.StatusOK)
		if !strings.Contains(page.words, "list.pdf") {
			t.Errorf("ACT-AC34 the address in the email of %s says %q", name, page.words)
		}
		givesTheFile(t, g, "ACT-AC34", e, "list.pdf", priceList)
	}
}

// TestWhoeverIsLetInAfterDaysHasThirtyDaysFromThen: a held message, one that waited over the plan's limit,
// and one that was let in, was spam for nine days and is let in again, also where the service stops right after.
func TestWhoeverIsLetInAfterDaysHasThirtyDaysFromThen(t *testing.T) { // ACT-AC35, E1, E29
	t.Parallel()
	letIn := []string{"elif@example.com", "priya@example.com", "marc@example.com"}
	for _, stops := range []bool{false, true} {
		t.Run(fmt.Sprintf("stops right after: %v", stops), func(t *testing.T) {
			t.Parallel()
			g := givesByEmail(t)
			fillsIn(t, g, 1, "f1", chrome, spam+"&name=Priya&email=priya@example.com")
			g.says("451 try again later")
			g.asksOn("f1", "Marc", "marc@example.com")
			g.in(g.acme, func(s *store.Store) {
				id := value(t, s.DB(), "SELECT id FROM submissions WHERE data LIKE '%marc@%'")
				if _, err := s.HoldByHand(id, "admin", store.NoLimit()); err != nil {
					t.Fatal(err)
				}
			})
			g.says("")
			g.allows(plan.Change{Messages: number(0)})
			fillsIn(t, g, 2, "f1", chrome, typedBy("Elif", "elif@example.com").Encode())
			g.settled()
			g.goesOn(9 * 24 * time.Hour)
			for _, who := range letIn {
				g.got("ACT-AC35 nine days later, not let in", who, 0)
			}
			if stops {
				g.says("451 try again later") // so that the stop comes before the email
			}
			g.allows(plan.Change{Messages: number(500)})
			g.goesOn(0)
			for _, who := range letIn[1:] {
				var id string
				g.in(g.acme, func(s *store.Store) {
					id = value(t, s.DB(), "SELECT id FROM submissions WHERE is_held = 1 AND data LIKE '%"+who+"%'")
				})
				owner := g.as(g.ada, g.acme)
				if a := owner.post(owner.root+"/admin/quarantine/"+id+"/restore", nil); a.status != http.StatusSeeOther {
					t.Fatalf("\"Not spam\" of %s is answered %d", who, a.status)
				}
			}
			g.settled()
			if stops {
				for _, who := range letIn {
					g.got("ACT-AC35 before the stop", who, 0)
				}
				g.startsAgain(func(d *hostedDeps) { withApps(d); d.sendsTo(g.box) })
				g.says("")
				g.goesOn(time.Hour) // the third try of who was let in before comes later than the second of the others
			}
			for _, who := range letIn {
				e := g.got("ACT-AC35 let in", who, 1)[0]
				givesTheFile(t, g, "ACT-AC35 let in", e, "list.pdf", priceList)
			}
			g.goesOn(29*24*time.Hour + 20*time.Hour)
			for _, who := range letIn {
				e := g.got("ACT-AC35 after 29 days", who, 1)[0]
				if page := opensGift(t, g, "ACT-AC35", e); !strings.Contains(page.words, "list.pdf") {
					t.Errorf("ACT-AC35 of %s, 29 days after the letting in, the page says %q, want the freebie", who, page.words)
				}
			}
			g.later(24 * time.Hour)
			for _, who := range letIn {
				e := g.got("ACT-AC35 after 30 days", who, 1)[0]
				if page := opensGift(t, g, "ACT-AC35", e); strings.Contains(page.words, "list.pdf") || !regexp.MustCompile(askedAgain).MatchString(page.words) {
					t.Errorf("ACT-AC35 of %s, more than 30 days after the letting in, the page says %q, want that the form is to be filled in again", who, page.words)
				}
			}
		})
	}
}

// TestAnAddressGetsAnotherEmailOnceItsThirtyDaysAreOver, and "Send again" begins them anew for its own key.
func TestAnAddressGetsAnotherEmailOnceItsThirtyDaysAreOver(t *testing.T) { // ACT-AC36, ACT-AC38, E30, E33
	t.Parallel()
	const day, who = 24 * time.Hour, "elif@example.com"
	g := givesByEmail(t)
	g.asksOn("f1", "Elif", who)
	g.later(29 * day)
	g.asksOn("f1", "Elif", "Elif+x@example.com")
	g.got("ACT-AC36 asked again after 29 days", who, 1)
	g.later(2 * day)
	g.asksOn("f1", "Elif", who)
	first := g.got("ACT-AC36 asked again after 31 days", who, 2)[1]

	g.later(10 * day)
	g.in(g.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("UPDATE runs SET state = 'failed', why = 'tries', tries = 5 WHERE kind = 'freebie'"); err != nil {
			t.Fatal(err)
		}
	})
	g.again("ACT-AC38", "Elif")
	second := g.got("ACT-AC38 sent again", who, 3)[2]
	gives := func(when string, e postbox.Email, want bool) {
		t.Helper()
		if page := opensGift(t, g, "E33", e); strings.Contains(page.words, "list.pdf") != want {
			t.Errorf("E33 %s the page says %q, want the freebie: %v", when, page.words, want)
		}
	}
	g.later(19 * day)
	gives("29 days after the first, its key:", first, true)
	g.later(2 * day)
	gives("31 days after the first, its key:", first, false)
	gives("21 days after the second, its key:", second, true)
	g.later(8 * day)
	gives("29 days after the second, its key:", second, true)
	g.later(2 * day)
	gives("31 days after the second, its key:", second, false)
}

// TestOneAddressGetsAFewEmailsADay, of all forms, waitlists and organizations together, whoever typed it.
// What is left out is left out for good, and its message is in the inbox.
func TestOneAddressGetsAFewEmailsADay(t *testing.T) { // ACT-R17, E30
	t.Parallel()
	const who, ofOne, inAll = "stranger@example.com", 3, 10
	g := givesByEmail(t)
	ids := []string{g.acme, g.box2(), g.organizationOf(g.mia, "Of Mia"), g.organizationOf(g.jon, "Of Jon")}
	for n, id := range ids {
		for i := range 5 {
			form := fmt.Sprintf("many-%d-%d", n, i)
			g.addsForm(id, store.Form{ID: form, Name: form})
			g.hosted.gives(id, form, "list.pdf", priceList)
		}
		list := fmt.Sprint("list-", n)
		g.addsWaitlist(id, store.Waitlist{ID: list, Name: "Launch", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
	}
	total := 0
	for n := range ids {
		// Two forms, a sign-up, and then three more forms of the same organization.
		for i := range 5 {
			if i == 2 {
				g.visitors++
				if a := writes(t, g, 200+n, fmt.Sprint("/w/list-", n), asJSON, "email="+who); a.status != http.StatusOK {
					t.Fatalf("the sign-up is answered %d", a.status)
				}
				g.settled()
			}
			g.asksOn(fmt.Sprintf("many-%d-%d", n, i), "Somebody", []string{who, "Stranger+a@Example.com"}[i%2])
		}
		total = min(total+ofOne, inAll)
		if got := emailsTo(g.box, who); got != total {
			t.Fatalf("ACT-R17 after %d organizations the address has %d emails today, want %d", n+1, got, total)
		}
	}
	g.in(g.acme, func(s *store.Store) {
		is := value(t, s.DB(), "SELECT count(*) || ' messages, ' || (SELECT count(*) FROM runs WHERE state = 'waits') || ' wait, ' || (SELECT count(*) FROM runs WHERE state = 'done') || ' sent' FROM submissions WHERE is_held = 0 AND form_id LIKE 'many-%'")
		if is != "5 messages, 0 wait, 2 sent" {
			t.Errorf("ACT-R17 Acme has %s, want 5 messages, of which 2 were sent the freebie, and none waits", is)
		}
	})
	last := lineFor(t, "ACT-R17", g.linesFor(g.ada, g.acme, "many-0-4"), "Somebody")
	last.isNotSent(t, "ACT-R17", ofToday)
	g.goesOn(25 * time.Hour)
	if got := emailsTo(g.box, who); got != total {
		t.Errorf("ACT-R17 a day later the address has %d emails, want still %d: what was left out is not sent later", got, total)
	}
	g.asksOn("many-0-4", "Somebody", who)
	if got := emailsTo(g.box, who); got != total+1 {
		t.Errorf("ACT-R17 asked again a day later the address has %d emails, want %d", got, total+1)
	}
}

// emailsTo is how many emails an address has, however it was typed.
func emailsTo(box *postbox.Box, who string) (n int) {
	local, _, _ := strings.Cut(who, "@")
	for _, m := range box.Got() {
		if len(m.To) == 1 && strings.HasPrefix(strings.ToLower(m.To[0]), local) {
			n++
		}
	}
	return n
}

var (
	ofToday = regexp.MustCompile(`(?i)\b(?:today|a day|the day)\b`)
	usedUp  = regexp.MustCompile(`(?i)month's emails are used up`)
	lacksIt = regexp.MustCompile(`(?i)not in your plan`)
)

// TestAFormFullOfStrangersEndsWithTheMonth: one email each until the month has none left, and an
// exception that takes the freebie away ends it at the next message, for this organization alone.
func TestAFormFullOfStrangersEndsWithTheMonth(t *testing.T) { // ACT-R17
	t.Parallel()
	g := givesByEmail(t)
	g.staysInMonth(2 * time.Hour)
	has := g.emailsLeft(5)
	asks := func(from, to int) {
		for n := from; n < to; n++ {
			g.asksOn("f1", "Somebody", fmt.Sprintf("s%02d@example.com", n))
		}
	}
	sent := func(when string, want int) {
		t.Helper()
		n := 0
		for i := range 40 {
			got := len(lettersTo(g.box, fmt.Sprintf("s%02d@example.com", i)))
			if n += got; got > 1 {
				t.Errorf("ACT-R17 %s stranger %d has %d emails", when, i, got)
			}
		}
		if n != want {
			t.Errorf("ACT-R17 %s %d emails went out, want %d", when, n, want)
		}
	}
	asks(0, 8)
	sent("with five emails left and eight strangers,", 5)
	g.emailsUsed("ACT-R17 with none left", has)
	g.allows(plan.Change{Emails: number(has + 20)})
	g.goesOn(time.Hour)
	sent("once there are more, by itself,", 5)
	asks(8, 10)
	sent("once there are more, of who comes then,", 7)
	no := false
	g.except(g.acme, plan.Change{Freebie: &no})
	asks(10, 13)
	sent("after an exception", 7)
	g.asksOn("f9", "Somebody", "s39@example.com")
	sent("after an exception, of the other organization,", 8)
	g.emailsUsed("ACT-R17 after an exception", has+2)
}

// TestTheMonthEndsBetweenThePageAndTheEmail.
func TestTheMonthEndsBetweenThePageAndTheEmail(t *testing.T) { // ACT-R18, PAY-E15, E69
	t.Parallel()
	const who = "elif@example.com"
	g := givesByEmail(t)
	g.staysInMonth(2 * time.Hour)
	g.says("451 try again later")
	v, at := g.asksOn("f1", "Elif", who)
	if page := v.get(at); !strings.Contains(page.words, alsoSent+who) {
		t.Fatalf("E69 while the email waits the page says %q", page.words)
	}
	g.emailsLeft(0)
	g.says("")
	g.goesOn(time.Hour)
	g.got("ACT-R18 with no email left", who, 0)
	if page := v.get(at); strings.Contains(strings.ToLower(page.words), "email") || !strings.Contains(page.words, "list.pdf") {
		t.Errorf("ACT-R18 the page, loaded again, says %q, want the freebie and nothing of an email", page.words)
	}
	lineFor(t, "ACT-R18", g.lines(), "Elif").isNotSent(t, "ACT-R18", usedUp)
	if says := g.messageSays(who); !usedUp.MatchString(says) {
		t.Errorf("ACT-R18 the message says %q, want that the month's emails are used up", says)
	}
	used, err := g.main.EmailsUsed(g.acme)
	if err != nil {
		t.Fatal(err)
	}
	g.again("ACT-R18 with no email left", "Elif")
	g.got("ACT-R18 pressed with no email left", who, 0)
	g.emailsUsed("ACT-R18 pressed with no email left", used)
	lineFor(t, "ACT-R18", g.lines(), "Elif").isNotSent(t, "ACT-R18", usedUp)

	g.goesOn(32 * 24 * time.Hour) // the 1st is over
	g.got("ACT-R18 in the next month, by itself", who, 0)
	g.allows(plan.Change{Emails: number(500)})
	g.goesOn(time.Hour)
	g.got("ACT-R18 with room again, by itself", who, 0)
	g.again("ACT-R18 with room again", "Elif")
	e := g.got("ACT-R18 sent again", who, 1)[0]
	givesTheFile(t, g, "ACT-R18", e, "list.pdf", priceList)
}

// TestSendAgainOfAnOrganizationSaysWhyNothingIsSent: nothing goes out, nothing is counted, and the button
// stays. The month is in TestTheMonthEndsBetweenThePageAndTheEmail.
func TestSendAgainOfAnOrganizationSaysWhyNothingIsSent(t *testing.T) { // ACT-AC38, E12
	t.Parallel()
	no := false
	for name, tc := range map[string]struct {
		then func(g *gifts)
		why  *regexp.Regexp
	}{
		"no email in the plan":   {func(g *gifts) { g.allows(plan.Change{Emails: number(0)}) }, lacksIt},
		"no freebie in the plan": {func(g *gifts) { g.allows(plan.Change{Freebie: &no}) }, lacksIt},
		"the emails of the day": {func(g *gifts) {
			g.addsWaitlist(g.acme, store.Waitlist{ID: "w1", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
			for n, list := range []string{"w2", "w3", "w1"} {
				if list != "w1" {
					g.addsWaitlist(g.acme, store.Waitlist{ID: list, Name: list, ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
				}
				writes(g.t, g, n, "/w/"+list, asJSON, "email=elif@example.com")
			}
			g.settled()
		}, ofToday},
		"the freebie is gone": {func(g *gifts) {
			g.in(g.acme, func(s *store.Store) {
				if err := s.RemoveFreebie("f1"); err != nil {
					g.t.Fatal(err)
				}
			})
		}, regexp.MustCompile(`(?i)no longer (?:given|there)`)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := givesByEmail(t)
			g.staysInMonth(2 * time.Hour)
			used, err := g.main.EmailsUsed(g.acme)
			if err != nil {
				t.Fatal(err)
			}
			g.says("550 no such mailbox")
			g.asksOn("f1", "Elif", "elif@example.com")
			g.emailsUsed("ACT-R17 by an email that was refused", used)
			g.says("")
			tc.then(g)
			had := len(lettersTo(g.box, "elif@example.com"))
			if used, err = g.main.EmailsUsed(g.acme); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				g.again("ACT-AC38 "+name, "Elif")
				lineFor(t, "ACT-AC38 "+name, g.lines(), "Elif").isNotSent(t, "ACT-AC38 "+name, tc.why)
			}
			g.goesOn(time.Hour)
			g.got("ACT-AC38 "+name, "elif@example.com", had)
			g.emailsUsed("ACT-AC38 "+name, used)
		})
	}
}

// TestAnEmailThatWaitsGoesByThePlanAsItIsThen.
func TestAnEmailThatWaitsGoesByThePlanAsItIsThen(t *testing.T) { // ACT-AC34, ACT-R17, E12, E13
	t.Parallel()
	const who = "elif@example.com"
	no, yes := false, true
	for name, change := range map[string]plan.Change{"the freebie": {Freebie: &no}, "the emails": {Emails: number(0)}} {
		t.Run("the plan loses "+name, func(t *testing.T) {
			t.Parallel()
			g := givesByEmail(t)
			v, at := g.asksOn("f1", "Before", "before@example.com")
			given := g.got("E12", "before@example.com", 1)[0]
			g.says("451 try again later")
			g.asksOn("f1", "Elif", who)
			g.says("")
			g.allows(change)
			g.goesOn(time.Hour)
			g.got("ACT-AC34 the plan has lost "+name, who, 0)
			if says := g.messageSays(who); !lacksIt.MatchString(says) {
				t.Errorf("ACT-AC34 the plan has lost %s, and the message says %q", name, says)
			}
			lineFor(t, "ACT-AC34", g.lines(), "Elif").isNotSent(t, "ACT-AC34", lacksIt)
			givesTheFile(t, g, "E12 what was given before", given, "list.pdf", priceList)
			if page := v.get(at); !strings.Contains(page.words, "list.pdf") {
				t.Errorf("E12 the page from before says %q", page.words)
			}
			g.allows(plan.Change{Freebie: &yes, Emails: number(500)})
			g.goesOn(time.Hour)
			g.got("E12 the plan has it again, by itself", who, 0)
		})
	}
	t.Run("the plan can't be read", func(t *testing.T) {
		t.Parallel()
		g := givesByEmail(t)
		g.says("451 try again later")
		g.asksOn("f1", "Elif", who)
		g.says("")
		plans := func(statement string) {
			t.Helper()
			if _, err := g.main.DB().Exec(statement); err != nil {
				t.Fatal(err)
			}
		}
		plans("ALTER TABLE plans RENAME TO zz_plans")
		g.goesOn(time.Hour)
		g.got("E13 while the plan can't be read", who, 0)
		plans("ALTER TABLE zz_plans RENAME TO plans")
		g.goesOn(time.Hour)
		g.got("E13 once it can be read", who, 1)
	})
}

// TestAnOrganizationThatIsPutBackSendsNoFreebie by itself.
func TestAnOrganizationThatIsPutBackSendsNoFreebie(t *testing.T) { // ACT-R18, E44
	t.Parallel()
	g := givesByEmail(t)
	g.says("451 try again later")
	g.asksOn("f1", "Elif", "elif@example.com")
	p, backups := g.beside()
	given := g.copies(p, backups)
	g.says("")
	p.command(t, "org", "restore", g.acme, given)
	g.behind.LookAtChanges(context.Background())
	g.goesOn(time.Hour)
	g.goesOn(24 * time.Hour)
	g.got("E44 after the copy was put back", "elif@example.com", 0)
	lineFor(t, "ACT-R18", g.lines(), "Elif").isNotSent(t, "ACT-R18", regexp.MustCompile(`(?i)backup`))
	g.again("ACT-R18", "Elif")
	e := g.got("ACT-R18 sent again", "elif@example.com", 1)[0]
	givesTheFile(t, g, "ACT-R18", e, "list.pdf", priceList)
}

// TestWhoGotItIsForWhoMayChangeTheForm, of its own organization.
func TestWhoGotItIsForWhoMayChangeTheForm(t *testing.T) { // ACT-AC38, ORG-AC9, ORG-AC16
	t.Parallel()
	g := givesByEmail(t)
	g.says("550 no such mailbox")
	g.asksOn("f1", "Elif", "elif@example.com")
	g.asksOn("f9", "Theirs", "theirs@example.com")
	g.says("")
	ours, theirs := g.lines()[0].again, g.linesFor(g.ben, g.box2(), "f9")[0].again
	if ours == nil || theirs == nil {
		t.Fatal("ACT-AC38 a line has no button")
	}
	mia := g.as(g.mia, g.acme)
	if wrong := isRefusal(mia, "GET", mia.get(mia.root+whoGotIt)); wrong != "" {
		t.Errorf("ACT-AC38 a member who opens the list: %s", wrong)
	}
	if wrong := isRefusal(mia, "POST", mia.post(ours.action, ours.values)); wrong != "" {
		t.Errorf("ACT-AC38 a member who presses %q: %s", sendItAgain, wrong)
	}
	ben := g.as(g.ben, g.box2())
	id := func(f *formOn) string {
		return regexp.MustCompile(`[0-9a-f-]{36}/again`).FindString(f.action[strings.Index(f.action, "/admin/"):])
	}
	for what, path := range map[string]string{
		"at his form, with their message": strings.Replace(theirs.action, id(theirs), id(ours), 1),
		"at their form, in his":           strings.Replace(ours.action, rootOf(g.acme), ben.root, 1),
		"at theirs":                       ours.action,
	} {
		if a := ben.post(path, ours.values); a.status != http.StatusNotFound {
			t.Errorf("ORG-AC9 the owner of another organization presses it %s: %d to %q, want 404", what, a.status, a.to)
		}
	}
	for _, path := range []string{rootOf(g.acme) + whoGotIt, ben.root + whoGotIt} {
		if a := ben.get(path); a.status != http.StatusNotFound || strings.Contains(a.body, "Elif") {
			t.Errorf("ORG-AC9 the owner of another organization opens %s: %d, want 404", path, a.status)
		}
	}
	g.settled()
	g.got("ORG-AC9", "elif@example.com", 0)
	g.got("ORG-AC9", "theirs@example.com", 0)
}

// TestTheLogOfTheServiceHasNeitherKeyNorAddress, also where our mail server quotes both.
func TestTheLogOfTheServiceHasNeitherKeyNorAddress(t *testing.T) { // ACT-AC34, ORG-AC34
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	logged := ownprocess.LogOf(t)
	g := givesByEmail(t)
	g.says("550 zz-refused KEY")
	g.asksOn("f1", "zz-elif", "zz-elif@example.com")
	g.again("ORG-AC34", "zz-elif")
	var keys []string
	token := g.token(g.ada, g.acme)
	var message string
	g.in(g.acme, func(s *store.Store) {
		message = value(t, s.DB(), "SELECT submission_id FROM gifts WHERE email LIKE 'zz-elif%'")
		keys = append(keys, value(t, s.DB(), "SELECT key FROM gifts WHERE submission_id = ?", message))
	})
	owner := g.as(g.ada, g.acme)
	where := map[string]string{
		"the log": logged.String(), "the list": owner.get(owner.root + whoGotIt).body, "the message": owner.get(owner.root + "/admin/forms/f1/submissions/" + message).body,
		"an agent": g.asks(token, "get_submission", map[string]any{"submission_id": message}),
	}
	quoted := regexp.MustCompile(`refused [A-Za-z0-9_-]{22,}`)
	for place, text := range where {
		if text == "" || quoted.MatchString(text) || strings.Contains(text, keys[0]) {
			t.Errorf("ORG-AC34 %s has a key, or nothing: %.900q", place, text)
		}
	}
	if !strings.Contains(where["the log"], "zz-refused") {
		t.Errorf("ORG-AC34 the log does not say why the email was refused, so this shows nothing: %.600q", where["the log"])
	}
	if strings.Contains(where["the log"], "zz-elif") {
		t.Errorf("ORG-AC34 the log has who the email was to: %.900q", where["the log"])
	}
	if strings.Contains(where["the list"]+where["the message"]+where["an agent"], "zz-refused") {
		t.Error("ORG-AC29 somebody is told the words of our own mail server")
	}
	if !regexp.MustCompile(`(?i)freebie`).MatchString(where["an agent"]) {
		t.Errorf("ACT-AC38 an agent is not told of the freebie's email: %.900q", where["an agent"])
	}
}
