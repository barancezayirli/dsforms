package handler

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What the pages say where a plan has no emails, before anything is typed (T14 of phase 2,
// ORG-AC25, ORG-R15, ORG-R16, waitlist.write.plan): in the one box of every limit, beside the
// field it is about, or in place of the form.

const notInYourPlan = "Email is not in your plan"

// member is a page driver whose reader has a role in an organization with a plan.
func (in *inside) member(p *aPlan, role roles.Role) {
	in.forms.Plan, in.waitlists.Plan, in.quarantine.Plan = p, p, p
	for _, b := range []*Base{&in.forms.Base, &in.waitlists.Base, &in.quarantine.Base} {
		b.Hosted, b.Everyone = true, roles.Who{}
	}
	in.as = role
}

// asksAbout fails unless a page has the box, once, with its button for an owner and whom to
// ask for anybody else.
func (a answered) asksAbout(t *testing.T, what string, owns bool, says ...string) {
	t.Helper()
	if n := strings.Count(a.words, notInYourPlan); n != 1 {
		t.Errorf("ORG-AC25 %s says %d times that emails are not in the plan, want once: %.600q", what, n, a.words)
		return
	}
	for _, want := range says {
		if !strings.Contains(plainWords(a.words), want) {
			t.Errorf("ORG-AC25 %s does not say %q: %q", what, want, plainWords(a.words))
		}
	}
	if found := otherPlans.FindString(a.words); found != "" {
		t.Errorf("ORG-D6 %s speaks of %q", what, found)
	}
	const to = "mailto:hello@forms.example?subject=Boxworks"
	if button := strings.Contains(a.body, `href="`+to+`"`) && strings.Contains(a.words, "Ask us for more"); button != owns {
		t.Errorf("ORG-R15 %s has a button to an email about the organization: %v, want %v", what, button, owns)
	}
	if asks := strings.Contains(plainWords(a.words), "Ask ben@example.com, the owner, for more."); asks == owns {
		t.Errorf("ORG-R15 %s says which owner to ask: %v, want %v", what, asks, !owns)
	}
}

// plainWords are words with one blank between them, and none before a comma or a dot.
func plainWords(s string) string {
	return regexp.MustCompile(` ([,.])`).ReplaceAllString(strings.Join(strings.Fields(strings.NewReplacer("\u2068", "", "\u2069", "").Replace(s)), " "), "$1")
}

// TestTheSettingsSayThatEmailsAreNotInThePlan, beside the field, whose address or words are
// kept and can be changed, on the page of a new one too.
func TestTheSettingsSayThatEmailsAreNotInThePlan(t *testing.T) { // ORG-AC25, ORG-R15, ORG-R16
	t.Parallel()
	in, _ := newFilled(t)
	run := func(s string) {
		if _, err := in.s.DB().Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	run(support.EmailTo("id = 'f1'", "sales@example.com"))
	run("UPDATE waitlists SET confirm_subject = 'You are in', confirm_body = 'Thank you.' WHERE id = 'w1'")
	p := &aPlan{now: time.Now(), forms: 5}
	for _, role := range []roles.Role{roles.Owner, roles.Admin} {
		in.member(p, role)
		for path, one := range map[string]struct {
			keeps []string
			field string
		}{
			"/admin/forms/f1/edit":     {[]string{`value="sales@example.com"`}, `name="email_to"`},
			"/admin/forms/new":         {nil, `name="email_to"`},
			"/admin/waitlists/w1/edit": {[]string{`value="You are in"`, "Thank you.</textarea>"}, `name="confirm_subject"`},
			"/admin/waitlists/new":     {nil, `name="confirm_subject"`},
		} {
			p.noEmails = false
			if a := in.get(path); a.code != 200 || strings.Contains(a.words, notInYourPlan) {
				t.Errorf("ORG-AC25 to %s %s is answered %d, and speaks of emails that the plan has: %v", role, path, a.code, strings.Contains(a.words, notInYourPlan))
			}
			p.noEmails = true
			a := in.get(path)
			a.asksAbout(t, "to "+string(role)+" "+path, role == roles.Owner)
			for _, kept := range append(one.keeps, one.field) {
				if !strings.Contains(a.body, kept) {
					t.Errorf("ORG-AC25 %s has no %s any more", path, kept)
				}
			}
			field := regexp.MustCompile(`<(?:input|textarea)[^>]*` + one.field + `[^>]*>`).FindString(a.body)
			if strings.Contains(field, "disabled") || strings.Contains(field, "readonly") {
				t.Errorf("ORG-AC25 %s can't be changed: %s", path, field)
			}
			// In the same card as the field, not at the head of the page.
			card := a.body[max(0, strings.LastIndex(a.body[:max(0, strings.Index(a.body, one.field))], `<div class="card`)):]
			card, _, _ = strings.Cut(card, "</form>")
			if !strings.Contains(card, notInYourPlan) {
				t.Errorf("ORG-AC25 %s says it, and not beside the field", path)
			}
		}
	}

	p.noEmails = true
	if a := in.post("/admin/forms/f1/edit", url.Values{"name": {"Contact"}, "email_to": {"help@example.com"}}); a.code != 302 {
		t.Errorf("ORG-AC25 another address is answered %d, want it saved: %.300q", a.code, a.words)
	}
	if a := in.post("/admin/waitlists/w1/edit", url.Values{"name": {"Launch"}, "confirm_subject": {"Welcome"}, "confirm_body": {"Hi."}}); a.code != 302 {
		t.Errorf("ORG-AC25 another subject is answered %d, want it saved: %.300q", a.code, a.words)
	}
	form, err := in.s.GetForm("f1")
	list, err2 := in.s.GetWaitlist("w1")
	if err != nil || err2 != nil || form.EmailTo != "help@example.com" || list.ConfirmSubject != "Welcome" || list.ConfirmBody != "Hi." {
		t.Errorf("ORG-AC25 kept are %q and %q, %q (%v, %v); want what was typed", form.EmailTo, list.ConfirmSubject, list.ConfirmBody, err, err2)
	}
}

// TestAPlanThatCantBeReadIsNotSaidToHaveNoEmails: the settings stand as they are, and the page
// says that something of it is missing.
func TestAPlanThatCantBeReadIsNotSaidToHaveNoEmails(t *testing.T) { // ORG-AC25, E15
	t.Parallel()
	in, _ := newFilled(t)
	p := &aPlan{now: time.Now(), forms: 5, noEmails: true, broken: "in force"}
	in.member(p, roles.Owner)
	for _, path := range []string{"/admin/forms/f1/edit", "/admin/waitlists/w1/edit"} {
		a := in.get(path)
		if a.code != 200 || strings.Contains(a.words, notInYourPlan) || !admits.MatchString(a.words) {
			t.Errorf("E15 with a plan that can't be read %s is answered %d: %.400q; want the page, with word that something is missing, and nothing claimed", path, a.code, a.words)
		}
	}
	p.broken = "more" // it is known that there are none, and not whom to ask
	if a := in.get("/admin/forms/f1/edit"); !strings.Contains(a.words, notInYourPlan) {
		t.Errorf("E15 whom to ask can't be read, and the settings don't say that emails are not in the plan: %.400q", a.words)
	}
}

// TestThePageToWriteToAWaitlistWithoutEmails: the box stands in place of the form, with how
// many people there are and that they can be exported.
func TestThePageToWriteToAWaitlistWithoutEmails(t *testing.T) { // ORG-AC25, ORG-R15, waitlist.write.plan
	t.Parallel()
	in, _ := newFilled(t) // three people are on w1, none on w2
	p := &aPlan{now: time.Now(), forms: 5, noEmails: true}
	const at = "/admin/waitlists/w1/broadcast"
	for _, role := range []roles.Role{roles.Owner, roles.Admin} {
		in.member(p, role)
		a := in.get(at)
		a.asksAbout(t, "to "+string(role)+" the page", role == roles.Owner, "3 people on this list", "You can still export them.")
		if strings.Contains(a.body, `action="`+at) || strings.Contains(a.body, `name="subject"`) || strings.Contains(a.words, "Send to") {
			t.Errorf("ORG-AC25 to %s the page has a form still", role)
		}
		if !strings.Contains(a.words, "Sent before") || !strings.Contains(a.words, "News") {
			t.Errorf("ORG-AC25 to %s the page doesn't say what was sent before", role)
		}
	}
	in.member(p, roles.Owner)
	in.get("/admin/waitlists/w2/broadcast").asksAbout(t, "the page of a waitlist without people", true)
	if a := in.get("/admin/waitlists/w2/broadcast"); regexp.MustCompile(`\b0 (people|persons)|export them`).MatchString(a.words) {
		t.Errorf("ORG-AC25 nobody is on it, and the page says %q", a.words)
	}
	if _, err := in.s.DB().Exec("DELETE FROM waitlist_entries WHERE id IN ('amir', 'bea')"); err != nil {
		t.Fatal(err)
	}
	in.get(at).asksAbout(t, "the page of one person", true, "1 person on this list")
}

// TestAnEmailThatIsPostedWithoutEmailsInThePlan: it was typed before they were switched off.
// Nothing is queued, and nothing typed is lost.
func TestAnEmailThatIsPostedWithoutEmailsInThePlan(t *testing.T) { // ORG-AC25, ORG-R16
	t.Parallel()
	in, _ := newFilled(t)
	p := &aPlan{now: time.Now(), forms: 5}
	in.member(p, roles.Owner)
	had, err := in.s.ListBroadcasts("w1")
	if err != nil {
		t.Fatal(err)
	}
	mail := url.Values{"subject": {"Doors open"}, "body": {"Come in, all of you."}, "people": {"3"}, "postal": {"1 Sample Street, 00000 Exampletown"}}
	p.noEmails = true
	for range 2 { // and pressed again
		a := in.post("/admin/waitlists/w1/broadcast", mail)
		a.asksAbout(t, "the answer", true, "3 people on this list")
		if a.code != 200 || !strings.Contains(a.words+a.body, "Doors open") || !strings.Contains(a.words+a.body, "Come in, all of you.") {
			t.Errorf("ORG-AC25 it is answered %d, and what was typed is gone: %q", a.code, a.words)
		}
	}
	if now, err := in.s.ListBroadcasts("w1"); err != nil || len(now) != len(had) {
		t.Errorf("ORG-AC25 %d emails were queued on a plan without them (%v)", len(now)-len(had), err)
	}
	p.noEmails = false
	if a := in.post("/admin/waitlists/w1/broadcast", mail); a.code != 302 {
		t.Errorf("ORG-AC25 with emails back it is answered %d: %.300q", a.code, a.words)
	}
}

// TestAnEmailThatIsHeldUpByThePlanSaysSo: how many have it, why it stopped, and that it goes on.
func TestAnEmailThatIsHeldUpByThePlanSaysSo(t *testing.T) { // ORG-AC25
	t.Parallel()
	in, _ := newFilled(t)
	if _, err := in.s.BroadcastToWaitlist(store.Broadcast{ID: "b2", WaitlistID: "w1", Subject: "Doors open", Body: "Come in."}, nil); err != nil {
		t.Fatal(err)
	}
	first, err := in.s.NextPendingDeliveries(1)
	if err != nil || len(first) != 1 {
		t.Fatal(first, err)
	}
	if err := in.s.MarkDeliverySent(first[0].ID); err != nil {
		t.Fatal(err)
	}
	p := &aPlan{now: time.Now(), forms: 5}
	in.member(p, roles.Owner)
	under := regexp.MustCompile(`(?i)\bsending\b|you can leave this page`)
	if a := in.get("/admin/waitlists/w1/broadcasts/b2"); !under.MatchString(a.words) || strings.Contains(a.words, notInYourPlan) {
		t.Errorf("ORG-AC25 with emails in the plan the page of one under way says %q", a.words)
	}
	p.noEmails = true
	a := in.get("/admin/waitlists/w1/broadcasts/b2")
	a.asksAbout(t, "the page of an email that stopped", true, "1 of 3 people got it")
	if !regexp.MustCompile(`(?i)goes on by itself`).MatchString(a.words) || under.MatchString(a.words) || regexp.MustCompile(`(?i)\bfailed after|\b[1-9] failed`).MatchString(a.words) {
		t.Errorf("ORG-AC25 the page of an email that stopped says %q; want that it goes on by itself, not that it is under way or failed", a.words)
	}
	if words := in.get("/admin/waitlists/w1/broadcast").words; under.MatchString(words) || !strings.Contains(words, "1 of 3 sent · stopped") {
		t.Errorf("ORG-AC25 the list of what was sent says %q; want of the one that 1 of 3 is sent and it stopped, not that it is under way", words)
	}
	// One that is through has nothing to go on with.
	if a := in.get("/admin/waitlists/w1/broadcasts/b1"); strings.Contains(a.words, notInYourPlan) || strings.Contains(a.words, "goes on") {
		t.Errorf("ORG-AC25 the page of an email that is through says %q", a.words)
	}
	// Where the plan can't be read it isn't said to be the reason.
	p.broken = "in force"
	if a := in.get("/admin/waitlists/w1/broadcasts/b2"); a.code != 200 || strings.Contains(a.words, notInYourPlan) || !admits.MatchString(a.words) {
		t.Errorf("E15 with a plan that can't be read the page is answered %d: %q", a.code, a.words)
	}
}

// TestAnEmailThatStoppedForTheMonthSaysSo: the emails are in the plan, and all of the month are
// used. The page says how many got it, why it stopped and when it goes on, and speaks of no
// failure and of no plan without emails.
func TestAnEmailThatStoppedForTheMonthSaysSo(t *testing.T) { // PAY-AC19, PAY-R18, design E15
	t.Parallel()
	in, _ := newFilled(t)
	if _, err := in.s.BroadcastToWaitlist(store.Broadcast{ID: "b2", WaitlistID: "w1", Subject: "Doors open", Body: "Come in."}, nil); err != nil {
		t.Fatal(err)
	}
	first, err := in.s.NextPendingDeliveries(1)
	if err != nil || len(first) != 1 {
		t.Fatal(first, err)
	}
	if err := in.s.MarkDeliverySent(first[0].ID); err != nil {
		t.Fatal(err)
	}
	p := &aPlan{now: time.Date(2027, time.March, 31, 22, 0, 0, 0, time.UTC), forms: 5, usedEmails: 9}
	under := regexp.MustCompile(`(?i)\bsending\b|you can leave this page`)
	for _, role := range []roles.Role{roles.Owner, roles.Admin} {
		in.member(p, role)
		p.usedEmails = 9
		if a := in.get("/admin/waitlists/w1/broadcasts/b2"); !under.MatchString(a.words) || strings.Contains(a.words, "are used") {
			t.Errorf("PAY-AC19 to %s with an email left the page of one under way says %q", role, a.words)
		}
		p.usedEmails = 10
		a := in.get("/admin/waitlists/w1/broadcasts/b2")
		for _, want := range []string{"The 10 emails of March are used", "1 of 3 people got it", "goes on by itself", "April 1"} {
			if n := strings.Count(plainWords(a.words), want); n != 1 {
				t.Errorf("PAY-AC19 to %s the page of an email that stopped says %q %d times, want once: %q", role, want, n, plainWords(a.words))
			}
		}
		if found := regexp.MustCompile(`(?i)not in your plan|\bfailed after|\b[1-9] failed`).FindString(a.words); found != "" || under.MatchString(a.words) {
			t.Errorf("PAY-AC19 to %s the page of an email that stopped says %q", role, a.words)
		}
		if words := in.get("/admin/waitlists/w1/broadcast").words; under.MatchString(words) || !strings.Contains(words, "1 of 3 sent · stopped") {
			t.Errorf("PAY-AC19 to %s the list of what was sent says %q; want of the one that 1 of 3 is sent and it stopped", role, words)
		}
		// One that is through has nothing to go on with.
		if a := in.get("/admin/waitlists/w1/broadcasts/b1"); strings.Contains(a.words, "are used") || strings.Contains(a.words, "goes on") {
			t.Errorf("PAY-AC19 to %s the page of an email that is through says %q", role, a.words)
		}
	}
	p.broken = "room"
	if a := in.get("/admin/waitlists/w1/broadcasts/b2"); a.code != 200 || strings.Contains(a.words, "are used") || !admits.MatchString(a.words) {
		t.Errorf("design E16 where the count can't be read the page is answered %d: %q; want word that something is missing, and nothing claimed", a.code, a.words)
	}
}

// TestAnEmailCanBeWrittenWhenTheMonthIsUsedUp: it waits, as one that stopped, and the page says so
// before it is typed. The settings are as they always are.
func TestAnEmailCanBeWrittenWhenTheMonthIsUsedUp(t *testing.T) { // PAY-AC19, PAY-R18, design E15
	t.Parallel()
	in, _ := newFilled(t)
	p := &aPlan{now: time.Date(2027, time.March, 31, 22, 0, 0, 0, time.UTC), forms: 5, usedEmails: 10}
	in.member(p, roles.Owner)
	const at = "/admin/waitlists/w1/broadcast"
	a := in.get(at)
	if !strings.Contains(a.body, `name="subject"`) || !strings.Contains(plainWords(a.words), "The 10 emails of March are used") || !strings.Contains(a.words, "April 1") {
		t.Errorf("PAY-AC19 the page to write to a waitlist says %q; want its form, that the emails of March are used, and that it goes out from April 1 on", plainWords(a.words))
	}
	if a := in.post(at, url.Values{"subject": {"Doors open"}, "body": {"Come in, all of you."}, "people": {"3"}}); a.code != 302 {
		t.Errorf("PAY-AC19 an email that is written then is answered %d, want it taken: %.300q", a.code, a.words)
	}
	var waits int
	if err := in.s.DB().QueryRow("SELECT count(*) FROM deliveries d JOIN broadcasts b ON b.id = d.broadcast_id WHERE b.subject = 'Doors open' AND d.status = 'pending'").Scan(&waits); err != nil || waits != 3 {
		t.Errorf("PAY-AC19 of the email that was written %d wait (%v), want 3", waits, err)
	}
	for _, path := range []string{"/admin/forms/f1/edit", "/admin/forms/new", "/admin/waitlists/w1/edit", "/admin/waitlists/new", at} {
		if a := in.get(path); a.code != 200 || strings.Contains(a.words, notInYourPlan) {
			t.Errorf("PAY-R18 with the month used up %s is answered %d and says that emails are not in the plan: %.400q", path, a.code, a.words)
		}
	}
}

// toNobody is a mail server that is there and is given nothing.
type toNobody struct{}

func (toNobody) SendNotification(store.Form, store.Submission) error { return nil }

// TestAHeldMessagePromisesNoEmailThatIsNotInThePlan, nor one of a month that has none left:
// giving it back tells the chat alone, or nobody.
func TestAHeldMessagePromisesNoEmailThatIsNotInThePlan(t *testing.T) { // ORG-AC25, ORG-R16, PAY-AC18
	t.Parallel()
	in, _ := newFilled(t) // h1 is held in f2, which has no chat
	in.quarantine.Notifier, in.quarantine.Webhook = toNobody{}, &noopWebhookSender{}
	if _, err := in.s.DB().Exec(support.EmailTo("id = 'f2'", "sales@example.com")); err != nil {
		t.Fatal(err)
	}
	p := &aPlan{now: time.Now(), forms: 5}
	in.member(p, roles.Owner)
	const sends = "sends the notification"
	if a := in.get("/admin/quarantine?sel=h1"); !strings.Contains(a.words, sends) {
		t.Fatalf("with emails in the plan the open message doesn't say that it %s: %q", sends, a.words)
	}
	p.usedEmails = 10
	if a := in.get("/admin/quarantine?sel=h1"); strings.Contains(a.words, sends) {
		t.Errorf("PAY-AC18 with all emails of the month used the open message says that it %s", sends)
	}
	p.noEmails, p.usedEmails = true, 0
	if a := in.get("/admin/quarantine?sel=h1"); strings.Contains(a.words, sends) {
		t.Errorf("ORG-AC25 without emails in the plan the open message says that it %s", sends)
	}
	if _, err := in.s.DB().Exec(support.ChatTo("id = 'f2'", "slack", "https://hooks.example/b")); err != nil {
		t.Fatal(err)
	}
	if a := in.get("/admin/quarantine?sel=h1"); !strings.Contains(a.words, sends) {
		t.Errorf("ORG-AC25 the chat is told whatever the plan, and the open message doesn't say so: %q", a.words)
	}
}

// answering is a sender that answers each email with the same.
type answering struct{ says error }

func (a answering) SendNotification(store.Form, store.Submission) error { return a.says }
func (a answering) SendLetter(string, string, letter.Letter) error      { return a.says }

// sends has f1 and w1 send all they can: by email with m, and to a chat.
func (in *inside) sends(m answering) {
	in.t.Helper()
	for _, change := range []string{
		support.EmailTo("id = 'f1'", "sales@example.com"), support.ChatTo("id = 'f1'", "slack", "https://hooks.example/a"),
		"UPDATE waitlists SET confirm_subject = 'You are in', confirm_body = 'Thank you.' WHERE id = 'w1'",
	} {
		if _, err := in.s.DB().Exec(change); err != nil {
			in.t.Fatal(err)
		}
	}
	work := new(underway.Work)
	in.submit.Notifier, in.submit.Webhook, in.submit.Work = m, &noopWebhookSender{}, work
	in.signup.Mailer, in.signup.Work = m, work
}

// writesOnce has one message come to f1 and one sign-up to w1, and waits for all they send.
func (in *inside) writesOnce() {
	in.t.Helper()
	in.post("/f/f1", url.Values{"message": {"Hello there"}})
	in.post("/w/w1", url.Values{"email": {"new@example.com"}})
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if left := in.submit.Work.Wait(ctx); len(left) > 0 {
		in.t.Fatalf("after %v these are under way: %v", support.Hangs, left)
	}
}

type mayHaveCome struct{}

func (mayHaveCome) Error() string       { return "the line broke" }
func (mayHaveCome) Unconfirmed() string { return "it may have arrived" }

// TestOnlyAnEmailThatWasHeldBackIsOwed: what went out, may have arrived, or is not in the plan is
// not sent later, neither of a new message nor of a sign-up.
func TestOnlyAnEmailThatWasHeldBackIsOwed(t *testing.T) { // ORG-AC25, ORG-R16, E15
	t.Parallel()
	for what, one := range map[string]struct {
		says error
		owed int
	}{
		"it went out":                 {nil, 0},
		"it may have arrived":         {fmt.Errorf("send: %w", mayHaveCome{}), 0},
		"it is not in the plan":       {fmt.Errorf("send: %w", ErrLeftOut), 0},
		"nobody can say if it may go": {fmt.Errorf("send: %w", ErrHeldBack), 1},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			in, _ := newFilled(t)
			in.sends(answering{one.says})
			// The messages with a step that waits, and the sign-ups that are owed.
			chats := 0 // runs of a chat that wait
			owed := func() (messages, entries []string) {
				chats = 0
				runs, _, err := in.s.DueRuns(time.Now(), 0)
				if err != nil {
					t.Fatal(err)
				}
				for _, one := range runs {
					if one.Kind != store.StepEmail {
						chats++
					}
					if !slices.Contains(messages, one.SubmissionID) {
						messages = append(messages, one.SubmissionID)
					}
				}
				entries, _, err = in.s.OwedEntries(0)
				if err != nil {
					t.Fatal(err)
				}
				return messages, entries
			}
			messages, entries := owed()
			before := chats
			in.writesOnce()
			m, e := owed()
			if chats != before {
				t.Errorf("ORG-AC25 %s: the chat, which was told, is owed too", what)
			}
			if len(m)-len(messages) != one.owed || len(e)-len(entries) != one.owed {
				t.Errorf("ORG-AC25 %s: %d messages and %d sign-ups more are to be told of, want %d of each", what, len(m)-len(messages), len(e)-len(entries), one.owed)
			}
		})
	}
}

// TestTheWordsOfAConfirmationDoNotContradictTheBox: where nobody gets one, the card doesn't say that
// each person does. Everywhere else it is as it was, to the byte.
func TestTheWordsOfAConfirmationDoNotContradictTheBox(t *testing.T) { // ORG-AC25, ORG-AC29
	t.Parallel()
	in, _ := newFilled(t)
	const gets = "Each new person gets it."
	const asItWas = "  <div class=\"card\">\n    <span class=\"card-title\">Confirmation email</span>\n    <p class=\"card-body\">" + gets + "</p>\n    \n<div class=\"field\">"
	paths := []string{"/admin/waitlists/w1/edit", "/admin/waitlists/new"}
	asBefore := func(where string) {
		t.Helper()
		for _, path := range paths {
			if a := in.get(path); a.code != 200 || !strings.Contains(a.body, asItWas) {
				_, card, _ := strings.Cut(a.body, "Confirmation email")
				t.Errorf("ORG-AC29 %s the card of the confirmation on %s has changed: %.220q", where, path, card)
			}
		}
	}
	asBefore("on an install")
	p := &aPlan{now: time.Now(), forms: 5}
	in.member(p, roles.Owner)
	asBefore("with emails in the plan")
	p.noEmails = true
	for _, path := range paths {
		if a := in.get(path); strings.Contains(a.words, gets) || !strings.Contains(a.words, notInYourPlan) || !strings.Contains(a.words, "Confirmation email") {
			t.Errorf("ORG-AC25 %s says %q beside the box: %v; want the box alone", path, gets, strings.Contains(a.words, gets))
		}
	}
}

// TestTheBoxStandsAloneWhereNoMailServerIsSetEither: one reason is enough, and it is the plan's.
func TestTheBoxStandsAloneWhereNoMailServerIsSetEither(t *testing.T) { // ORG-AC25, waitlist.write.plan
	t.Parallel()
	in, _ := newFilled(t)
	p := &aPlan{now: time.Now(), forms: 5}
	in.member(p, roles.Owner)
	in.waitlists.NoMail = true
	const off = "Email sending is off just now"
	const at = "/admin/waitlists/w1/broadcast"
	if a := in.get(at); !strings.Contains(a.words, off) {
		t.Fatalf("without a mail server the page doesn't say so: %q", a.words)
	}
	p.noEmails = true
	if a := in.get(at); strings.Contains(a.words, off) || !strings.Contains(a.words, notInYourPlan) {
		t.Errorf("ORG-AC25 on a plan without emails the page says %q", a.words)
	}
}

// TestAnInstallSaysNothingOfAPlan on any of these pages.
func TestAnInstallSaysNothingOfAPlan(t *testing.T) { // ORG-AC29, ORG-R18
	t.Parallel()
	in, _ := newFilled(t)
	for _, path := range []string{"/admin/forms/f1/edit", "/admin/forms/new", "/admin/waitlists/w1/edit", "/admin/waitlists/new", "/admin/waitlists/w1/broadcast", "/admin/waitlists/w1/broadcasts/b1"} {
		if a := in.get(path); a.code != 200 || regexp.MustCompile(`(?i)\bplan\b|ask us`).MatchString(a.words) {
			t.Errorf("ORG-AC29 on an install %s is answered %d and says %q", path, a.code, a.words)
		}
	}
}
