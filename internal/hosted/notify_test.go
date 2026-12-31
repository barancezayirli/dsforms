package hosted

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// What the yes of an address outside of an organization is here by itself: what is asked of
// an address, the pages behind its link, and which of the two emails goes to whom. How it
// goes together in a whole program is in hosted_notify_test.go, and what a page says while a
// link is on its way in on_its_way_test.go.

const (
	oldLink   = "It works for 7 days, and only once."
	usedToday = welcomesOfOne // emails of one organization to one address
)

// yeses is an organization that asks addresses for their yes, with a mailbox that takes all.
type yeses struct {
	*asking
	box *mailbox
}

func newYeses(t *testing.T) *yeses {
	t.Helper()
	y := &yeses{asking: newAsking(t)}
	y.box = y.pages.mail
	y.a.Store, y.a.Mailer = y.main, y.box
	return y
}

func (y *yeses) must(err error) {
	y.t.Helper()
	if err != nil {
		y.t.Fatal(err)
	}
}

// link asks an address, and gives the path of the button that came there.
func (y *yeses) link(to string) string {
	y.t.Helper()
	had := y.mails()
	if answer, whom := y.Ask(to, y.by, true); answer != handler.LinkSent || whom != to {
		y.t.Fatalf("asking %s answers %d of %q", to, answer, whom)
	}
	y.waits()
	if n := y.mails(); n != had+1 || y.last().to != to {
		y.t.Fatalf("ORG-AC36 %d emails went, the last to %s, want one to %s", n-had, y.last().to, to)
	}
	return y.last().link
}

// is fails unless an address stands so for the pages.
func (y *yeses) is(when string, want handler.Consent) {
	y.t.Helper()
	got, err := y.Of(want.Address)
	got.AskAgain, want.AskAgain = got.AskAgain.UTC(), want.AskAgain.UTC() // one moment, wherever it is said
	if err != nil || got != want {
		y.t.Errorf("ORG-AC36 %s the address stands as %+v, %v, want %+v", when, got, err, want)
	}
}

// gets fails unless whether an address gets a message that came then is as wanted.
func (y *yeses) gets(when, address string, came time.Time, want bool) {
	y.t.Helper()
	if got, err := y.Gets(address, came); err != nil || got != want {
		y.t.Errorf("ORG-AC36 %s: %s gets a message that came at %s: %v, %v, want %v", when, address, came, got, err, want)
	}
}

// reads is a page without what sets its names apart.
func (y *yeses) reads(method, path string, form url.Values) (int, string) {
	y.t.Helper()
	status, page := y.ask(method, path, form)
	return status, html.UnescapeString(plainly(aTag.ReplaceAllString(mainOf.FindString(page), "")))
}

func (y *yeses) tells(method, path string, words ...string) {
	y.t.Helper()
	status, page := y.reads(method, path, nil)
	for _, one := range words {
		if status != http.StatusOK || !strings.Contains(strings.Join(strings.Fields(page), " "), one) {
			y.t.Errorf("ORG-AC36 %s %s answers %d, want 200 with %q: %q", method, path, status, one, strings.Join(strings.Fields(page), " "))
		}
	}
}

// saysYes presses the button of a link.
func (y *yeses) saysYes(link string) {
	y.t.Helper()
	y.says("POST", link, nil, http.StatusFound, "")
	y.tells("GET", "/notify/done", "You get the new messages of Acme", "from now on.")
}

func TestTheQuestionAndTheYes(t *testing.T) { // ORG-AC36, ORG-R20, confirm.link.notify, .done
	t.Parallel()
	y := newYeses(t)
	y.is("before it was asked", handler.Consent{Address: outside, Needed: true})
	link := y.link(outside)
	if subject := plainly(y.last().subject); subject != "New messages of “Acme”" {
		t.Errorf("ORG-AC36 the email that asks is %q", subject)
	}
	y.is("while the link is out", handler.Consent{Address: outside, Needed: true, LinkOut: true})
	if answer, whom := y.Ask(outside, y.by, false); answer != handler.NoLink || whom != "" {
		t.Errorf("ORG-AC36 asked once more while a link is out it answers %d of %q, want that none is due", answer, whom)
	}

	for range 2 { // to look is no yes
		y.tells("GET", link, "Get the new messages of Acme?", "Acme wants to send every new message of its forms to "+outside+".", "Yes, send them here", "You don't know Acme? Then close this page.")
	}
	y.is("after a look at the page", handler.Consent{Address: outside, Needed: true, LinkOut: true})
	y.gets("before the yes", outside, y.now(), false)

	y.later(time.Hour)
	before := y.now().Add(-time.Minute)
	y.saysYes(link)
	y.tells("GET", "/notify/done", "They come to "+outside+" from now on.")
	y.is("after the yes", handler.Consent{Address: outside})
	y.gets("after the yes", outside, y.now().Add(time.Minute), true)
	y.gets("after the yes", outside, before, false)
	if answer, _ := y.Ask(outside, y.by, true); answer != handler.NoLink {
		t.Errorf("ORG-AC36 asked after the yes it answers %d, want that no link is due", answer)
	}

	y.saysYes(link) // pressed twice
	y.tells("GET", link, "This link is too old", oldLink)
	y.later(invitePressed + time.Second)
	y.tells("POST", link, "This link is too old", oldLink)
	y.is("after a link that was used", handler.Consent{Address: outside})

	y.jar = map[string]string{} // another browser
	y.says("GET", "/notify/done", nil, http.StatusFound, "")
}

func TestALinkThatAsksNoMore(t *testing.T) { // ORG-AC36, ORG-AC34, auth.verify.old
	t.Parallel()
	y := newYeses(t)
	never, _, err := access.NewLink()
	y.must(err)
	first := y.link(outside)
	second := y.link(outside)
	for what, link := range map[string]string{"no link at all": "/notify/zz", "one that never was": "/notify/" + never, "one before the newest": first} {
		for _, method := range []string{"GET", "POST"} {
			status, page := y.reads(method, link, nil)
			if status != http.StatusOK || !strings.Contains(page, "This link is too old") || !strings.Contains(page, oldLink) {
				t.Errorf("ORG-AC36 %s of %s is answered %d: %q", method, what, status, page)
			}
			if strings.Contains(page, "Acme") || strings.Contains(page, outside) {
				t.Errorf("ORG-AC34 %s of %s names whom it was about: %q", method, what, page)
			}
		}
	}
	y.is("after links that say nothing", handler.Consent{Address: outside, Needed: true, LinkOut: true})

	y.later(inviteLife - time.Minute)
	y.tells("GET", second, "Get the new messages of Acme?")
	y.later(time.Minute)
	for _, method := range []string{"GET", "POST"} {
		y.tells(method, second, "This link is too old", "It worked for 7 days. Ask Acme to send it again.")
	}
	y.is("after its seven days", handler.Consent{Address: outside, Needed: true})
	y.saysYes(y.link(outside)) // and another one works
}

// TestALinkThatIsRefusedTakesNobodysPlace: the one before it still asks, and gives the yes.
func TestALinkThatIsRefusedTakesNobodysPlace(t *testing.T) { // ORG-AC36
	t.Parallel()
	y := newYeses(t)
	link := y.link(outside)
	y.box.refuses = true
	if answer, _ := y.Ask(outside, y.by, true); answer != handler.LinkSent {
		t.Errorf("ORG-AC36 asked once more it answers %d, want that a link goes out", answer)
	}
	y.waits()
	y.is("after one that was refused", handler.Consent{Address: outside, Needed: true, LinkOut: true, Failed: true})
	y.tells("GET", link, "Get the new messages of Acme?")
	y.saysYes(link)
}

// beside is another organization that asks, by the same pages.
func (y *yeses) beside(name string) *yeses {
	y.t.Helper()
	owner, err := anAccount(y.main.Main, name+"@people.example")
	y.must(err)
	o, err := y.main.CreateOrganization(name, owner.ID)
	y.must(err)
	other := *y.asking
	other.id, other.by, other.Consents = o.ID, owner.ID, y.a.Consents(y.b, o.ID)
	return &yeses{asking: &other, box: y.box}
}

func TestAYesIsForTheOneThatAsked(t *testing.T) { // ORG-AC36, ORG-R20, ORG-AC9
	t.Parallel()
	y := newYeses(t)
	other := y.beside("Harbour")
	ours, theirs := y.link(outside), other.link(outside)
	y.tells("GET", ours, "Get the new messages of Acme?")
	y.tells("GET", theirs, "Get the new messages of Harbour?")
	y.saysYes(ours)
	y.is("after a yes to it", handler.Consent{Address: outside})
	other.is("after a yes to another", handler.Consent{Address: outside, Needed: true, LinkOut: true})
	other.gets("after a yes to another", outside, y.now().Add(time.Minute), false)
	y.tells("GET", theirs, "Get the new messages of Harbour?") // it still asks

	// Of its own people nobody is asked, and those of another are strangers.
	y.is("of a member", handler.Consent{Address: "mia@people.example"})
	y.gets("of a member", "mia@people.example", y.now(), true)
	if answer, _ := y.Ask("MIA@people.example", y.by, true); answer != handler.NoLink {
		t.Errorf("ORG-R20 a member is asked for a yes: %d", answer)
	}
	other.is("of a member of another", handler.Consent{Address: "mia@people.example", Needed: true})
}

// TestAnAddressThatIsNowhere has no yes to give: nobody is asked, and nobody gets anything.
func TestAnAddressThatIsNowhere(t *testing.T) { // ORG-AC36
	t.Parallel()
	y := newYeses(t)
	for _, typed := range []string{"sales", "sales@lind", "one@lind.example, two@lind.example", "@lind.example"} {
		y.is("typed as "+typed, handler.Consent{Address: typed, Needed: true, Nowhere: true})
		y.gets("typed as "+typed, typed, y.now(), false)
		if answer, whom := y.Ask(typed, y.by, true); answer != handler.NoLink || whom != "" {
			t.Errorf("ORG-AC36 %q is asked for a yes: %d of %q", typed, answer, whom)
		}
	}
	y.waits()
	if n := y.mails(); n != 0 {
		t.Errorf("ORG-AC36 %d emails went to an address that is nowhere", n)
	}
	// With a name before it, it is the one address in it.
	if c, err := y.Of("Sales <Sales@Lind.example>"); err != nil || !c.Needed || c.Nowhere || !strings.EqualFold(c.Address, outside) {
		t.Errorf("ORG-AC36 an address with a name stands as %+v, %v", c, err)
	}
}

// twoKinds is a mail server that keeps which of the two emails about a message went to whom.
type twoKinds struct {
	*mailbox
	went []string
	ends []string // the links that end the emails to whom each went, "" to somebody of the organization
	says error
}

func (k *twoKinds) keeps(kind string, form store.Form, sub store.Submission, ends string) error {
	if k.says == nil {
		k.ends = append(k.ends, ends)
		k.went = append(k.went, kind+" to "+form.EmailTo+" of "+sub.ID)
	}
	return k.says
}

func (k *twoKinds) SendNotification(form store.Form, sub store.Submission) error {
	return k.keeps("the one for its people", form, sub, "")
}

func (k *twoKinds) SendNotificationOutside(form store.Form, sub store.Submission, organization, ends string) error {
	return k.keeps("the one of "+organization, form, sub, ends)
}

// mailed is what became of a message to an address that came then.
func (y *yeses) mailed(k *twoKinds, to string, came time.Time) (string, error) {
	k.went, k.ends = nil, nil
	err := y.b.Mail(y.id, k).SendNotification(store.Form{ID: "f", EmailTo: to}, store.Submission{ID: "m", CreatedAt: came})
	return strings.Join(k.went, ", "), err
}

func TestWhoGetsWhichEmail(t *testing.T) { // ORG-AC36, ORG-R20, ORG-R16
	t.Parallel()
	y, k := newYeses(t), &twoKinds{}
	y.saysYes(y.link(outside))
	const ours, theirs = "the one for its people to %s of m", "the one of “\u2068Acme\u2069” to %s of m"
	many, none := 99, 0
	yes, no := &many, &none
	now, before := y.now().Add(time.Second), y.now().Add(-time.Second)
	for _, c := range []struct {
		what, to string
		came     time.Time
		emails   *int
		want     string // "" for none
		err      error
	}{
		{"a member", "mia@people.example", before, yes, ours, nil},
		{"a member, in capitals and with a name", "Mia <MIA@People.Example>", now, yes, ours, nil},
		{"one that said yes", outside, now, yes, theirs, nil},
		{"one that said yes, in capitals", strings.ToUpper(outside), now, yes, theirs, nil},
		{"one that said yes later", outside, before, yes, "", handler.ErrLeftOut},
		{"one that said nothing", "other@lind.example", now, yes, "", handler.ErrLeftOut},
		{"what is no one address, which the sender refuses", "a@lind.example, b@lind.example", now, yes, ours, nil},
		{"one that said yes, in a plan without these emails", outside, now, no, "", handler.ErrLeftOut},
		{"a member, in a plan without these emails", "mia@people.example", now, no, "", handler.ErrLeftOut},
	} {
		y.must(y.main.SetException(service.Exception{Organization: y.id, Why: "zz", Exception: plan.Exception{Change: plan.Change{Emails: c.emails}, LastDay: y.now().AddDate(1, 0, 0)}}))
		want := c.want
		if want != "" {
			want = fmt.Sprintf(want, c.to)
		}
		if went, err := y.mailed(k, c.to, c.came); went != want || !errors.Is(err, c.err) || (err == nil) != (c.err == nil) {
			t.Errorf("ORG-AC36 to %s went %q, %v, want %q, %v", c.what, went, err, want, c.err)
		}
	}
	// In such a plan the settings say nothing of an address, and ask nobody.
	if c, err := y.Of("other@lind.example"); err != nil || c != (handler.Consent{}) {
		t.Errorf("ORG-R16 without these emails an address stands as %+v, %v, want nothing to say", c, err)
	}
	if answer, whom := y.Ask("other@lind.example", y.by, true); answer != handler.NoLink || whom != "" {
		t.Errorf("ORG-R16 without these emails an address is asked: %d of %q", answer, whom)
	}

	y.must(y.main.SetException(service.Exception{Organization: y.id, Why: "zz", Exception: plan.Exception{Change: plan.Change{Emails: yes}, LastDay: y.now().AddDate(1, 0, 0)}}))
	k.says = errors.New("452 full")
	for _, to := range []string{outside, "mia@people.example"} {
		if _, err := y.mailed(k, to, now); !errors.Is(err, k.says) {
			t.Errorf("the mail server says %v of the one to %s, and whoever sends is told %v", k.says, to, err)
		}
	}
}

// TestWhatCanNotBeReadIsHeldBack: with each question to the main database refused in its turn,
// no email goes, it is said once in the log however often it is tried, and it goes afterwards.
func TestWhatCanNotBeReadIsHeldBack(t *testing.T) { // ORG-AC36, ORG-R16, design E15
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	y, k := newYeses(t), &twoKinds{}
	y.saysYes(y.link(outside))
	now := y.now().Add(time.Second)
	q := dbfail.Watch(t, y.main.DB())
	for to, least := range map[string]int{outside: 3, "mia@people.example": 2} { // the plan, the address, and the name
		send := func() { _, _ = y.mailed(k, to, now) }
		q.Unwatched(send) // the first email to an address has its link made (notify_end_test.go)
		all := q.During(nil, send)
		if len(k.went) != 1 || all < least {
			t.Fatalf("to %s went %q after %d questions, so this tests nothing", to, k.went, all)
		}
		for n := range all {
			said := ownprocess.Logged(func() {
				for range 3 {
					q.During(func(at int) bool { return at == n+1 }, func() {
						defer y.waits() // one that is given back is so beside this, and is no question of the next
						if went, err := y.mailed(k, to, now); went != "" || !errors.Is(err, handler.ErrHeldBack) {
							t.Errorf("design E15 with question %d of %d refused went %q to %s, %v, want none and that it is held back", n+1, all, went, to, err)
						}
					})
				}
			})
			if lines := strings.Count(said, "\n"); lines != 1 || !strings.Contains(said, y.id) || strings.Contains(said, to) {
				t.Errorf("design E15 with question %d of %d refused three times the log says, want one line that names the organization alone:\n%s", n+1, all, said)
			}
			if went, err := y.mailed(k, to, now); went == "" || err != nil {
				t.Errorf("design E15 once it can be read again went %q to %s, %v", went, to, err)
			}
		}
	}
}

// TestTheQuestionWhileTheDatabaseCanNotBeRead: what the settings ask is an error and never a
// yes, a link is out only where one went, and the pages say that something went wrong and
// leave the link as it was.
func TestTheQuestionWhileTheDatabaseCanNotBeRead(t *testing.T) { // ORG-AC36, design E15
	t.Parallel()
	y := newYeses(t)
	q := dbfail.Watch(t, y.main.DB())
	// refused does something with each of its questions refused in turn.
	refused := func(what string, does func(at string)) {
		t.Helper()
		all := q.During(nil, func() { does("") })
		if all == 0 {
			t.Fatalf("%s asks nothing of the database, so this tests nothing", what)
		}
		for n := range all {
			q.During(func(at int) bool { return at == n+1 }, func() { does(fmt.Sprintf("%s, with question %d of %d refused", what, n+1, all)) })
		}
	}

	refused("how it stands", func(at string) {
		if c, err := y.Of(outside); at != "" && (err == nil || c != (handler.Consent{})) {
			t.Errorf("design E15 %s: %+v, %v, want an error and nothing said", at, c, err)
		}
	})
	refused("whether it gets a message", func(at string) {
		if gets, err := y.Gets("mia@people.example", y.now()); at != "" && (gets || err == nil) {
			t.Errorf("design E15 %s: %v, %v, want an error", at, gets, err)
		}
	})
	kept := 0
	refused("asking", func(at string) {
		y.later(48 * time.Hour) // past what one address gets in a day
		had := y.mails()
		answer, whom := y.Ask(outside, y.by, true)
		y.waits()
		went := y.mails() - had
		if at != "" && (whom != outside || answer != handler.LinkFailed && answer != handler.LinkSent || (answer == handler.LinkSent) != (went == 1)) {
			t.Errorf("ORG-AC36 %s: it answers %d of %q and %d emails went", at, answer, whom, went)
		}
		if answer == handler.LinkFailed {
			kept++
		}
	})
	if kept < 3 { // the plan, the address, and the link itself
		t.Errorf("only %d questions kept a link from going, so this tests little", kept)
	}

	link := y.link(outside)
	refused("the page of the link", func(at string) {
		if at != "" {
			y.breaks("GET", link, nil)
		} else {
			y.tells("GET", link, "Get the new messages of Acme?")
		}
	})
	all := 0
	q.Unwatched(func() { y.tells("GET", link, "Yes, send them here") })
	for n := 1; ; n++ { // until none is left to refuse: that one is the yes
		var status int
		all = q.During(func(at int) bool { return at == n }, func() { status, _ = y.ask("POST", link, nil) })
		if all < n {
			if status != http.StatusFound {
				t.Errorf("ORG-AC36 with nothing refused the yes is answered %d", status)
			}
			break
		}
		if status != http.StatusInternalServerError {
			t.Errorf("design E15 with question %d of the yes refused it is answered %d, want 500", n, status)
		}
		q.Unwatched(func() {
			y.is("after a yes that broke", handler.Consent{Address: outside, Needed: true, LinkOut: true})
		})
	}
	y.is("after the yes", handler.Consent{Address: outside})
	refused("the page after the yes", func(at string) {
		if at != "" {
			y.breaks("GET", "/notify/done", nil)
		} else {
			y.tells("GET", "/notify/done", "You get the new messages of Acme")
		}
	})
}

// TestTheEmailsOfADayAreUsedUp: links and confirmations of one organization to one address are
// counted together, and those of all organizations.
func TestTheEmailsOfADayAreUsedUp(t *testing.T) { // ORG-AC36, ORG-AC25, design E17
	t.Parallel()
	y := newYeses(t)
	const other = "other@lind.example"
	mail := y.b.Mail(y.id, &twoKinds{mailbox: y.box})
	y.must(mail.SendLetter(strings.ToUpper(outside), "Welcome", letter.Letter{}))

	// What the mail server refused is not counted, of either.
	y.box.refuses = true
	for range usedToday + 1 {
		if err := mail.SendLetter(outside, "Welcome", letter.Letter{}); err == nil || errors.Is(err, handler.ErrLeftOut) {
			t.Fatalf("ORG-AC25 a confirmation that is refused: %v, want what the mail server said", err)
		}
		if answer, _ := y.Ask(outside, y.by, true); answer != handler.LinkSent {
			t.Fatalf("ORG-AC36 after links that were refused it answers %d, want that one goes out", answer)
		}
		y.waits()
	}
	y.is("after links that were refused", handler.Consent{Address: outside, Needed: true, Failed: true})
	y.box.refuses = false

	for range usedToday - 1 {
		y.link(outside)
	}
	had := y.mails()
	if answer, whom := y.Ask(outside, y.by, true); answer != handler.NoMoreLinks || whom != outside {
		t.Errorf("ORG-AC36 beyond the emails of the day it answers %d of %q, want that the address got them", answer, whom)
	}
	if err := mail.SendLetter(outside, "Welcome", letter.Letter{}); !errors.Is(err, handler.ErrLeftOut) {
		t.Errorf("ORG-AC25 a confirmation beyond the emails of the day: %v, want that it is left out", err)
	}
	y.waits()
	if n := y.mails() - had; n != 0 {
		t.Errorf("ORG-AC36 %d emails went beyond those of the day", n)
	}
	y.link(other) // another address has its own

	// Of all organizations together, whoever they are.
	sent := usedToday
	refusals := 0
	for _, name := range []string{"Harbour", "Shed", "Mill", "Forge"} {
		z := y.beside(name)
		for range usedToday {
			answer, _ := z.Ask(outside, z.by, true)
			z.waits()
			switch {
			case sent < welcomesToOne && answer == handler.LinkSent:
				sent++
			case sent == welcomesToOne && answer == handler.NoMoreLinks:
				refusals++
			default:
				t.Errorf("ORG-AC36 after %d emails of the day, of %d, %s is answered %d", sent, welcomesToOne, name, answer)
			}
		}
		if refusals > 0 {
			z.link("third@lind.example") // what was refused took nothing of another address
			// Nor of its own number: it sends the next that there is room for.
			y.later(24*time.Hour + time.Minute)
			z.link(outside)
			break
		}
	}
	if sent != welcomesToOne || refusals == 0 {
		t.Errorf("ORG-AC36 %d emails went to one address of all organizations, and %d were refused, want %d and then none", sent, refusals, welcomesToOne)
	}
	y.later(48 * time.Hour)
	y.link(outside)
}

// TestTooManyLinksOfOneOrganization: it asks one address after the other, and is told that it
// is not the address that got too many.
func TestTooManyLinksOfOneOrganization(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	y := newYeses(t)
	address := func(n int) string { return fmt.Sprintf("n%d@lind.example", n) }
	for n := range invitesInADay {
		y.link(address(n))
	}
	last := address(invitesInADay)
	if answer, _ := y.Ask(last, y.by, false); answer != handler.TooManyLinks {
		t.Errorf("ORG-AC36 after %d links to as many addresses it answers %d, want too many", invitesInADay, answer)
	}
	y.waits()
	if n := y.mails(); n != invitesInADay {
		t.Errorf("ORG-AC36 %d emails went, want %d", n, invitesInADay)
	}
	y.is("after a link that was one too many", handler.Consent{Address: last, Needed: true})
	other := y.beside("Harbour")
	other.link(last) // the address itself has all of its day
}

// TestALinkIsMadeWithOneConnection: whether an address may have one more is asked inside the write that
// keeps the link, which holds a connection of the main database. A second that is waited for there
// fails the test with the name of who waits (dbfail.OneConnection).
func TestALinkIsMadeWithOneConnection(t *testing.T) { // T32, E12, ORG-AC36
	t.Parallel()
	y := newYeses(t)
	dbfail.OneConnection(t, y.main.DB())
	asked := 0
	for answer := handler.LinkSent; answer == handler.LinkSent; asked++ {
		if asked > 100 {
			t.Fatal("ORG-AC36 an address gets as many links as are asked for")
		}
		answer, _ = y.Ask(outside, y.by, true)
		y.waits()
		if answer != handler.LinkSent && answer != handler.NoMoreLinks && answer != handler.TooManyLinks {
			t.Fatalf("link %d is answered %d, want that it is sent, or that there are no more", asked+1, answer)
		}
	}
	if n := y.mails(); n != asked-1 || n < 1 {
		t.Errorf("ORG-AC36 %d emails went for %d questions, want one for each but the last", n, asked)
	}
}
