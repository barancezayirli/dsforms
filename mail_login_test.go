package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/store"
)

// A mail server that says no to us and not to an address, for a while: somebody changed the password of
// its login (review of the end of phase 4). Which answer is about what is a table in
// internal/mail/steps_test.go; here is what becomes of the emails.

const (
	itsLogin    = "zz-login@boxworks.example"
	itsPassword = "zz-secret"
	// noLogin quotes both, as some servers do.
	noLogin     = "535 5.7.8 wrong: " + itsLogin + " " + itsPassword
	loginIsNo   = "The mail server refused the login"
	theirOwner  = "owner@boxworks.example"
	theirVisits = "ada@people.example"
	theirSignUp = "lin@people.example"
)

func logsIn(m *mail.Mailer) { m.User, m.Pass = itsLogin, itsPassword }

// owesThree has somebody fill in a form that writes to its owner and gives a file, and somebody else sign
// up to a list that confirms, while the mail server says no.
func (d *stranged) owesThree() (form, message, list string) {
	d.t.Helper()
	form = d.next("form")
	aForm(d.t, d.s, form, "Quote request")
	ofSteps(d.t, d.s, form, "email "+theirOwner)
	givesFile(d.t, d.s, form, "list.pdf", priceList)
	list = d.aList()
	d.fillsIn(form, theirVisits)
	d.signsUp(list, theirSignUp)
	return form, value(d.t, d.s.DB(), "SELECT id FROM submissions WHERE form_id = ?", form), list
}

// eachHas fails unless each of these has so many emails.
func (d *stranged) eachHas(item string, want int, all ...string) {
	d.t.Helper()
	for _, who := range all {
		if got := emailsTo(d.box, who); got != want {
			d.t.Errorf("%s %s has %d emails, want %d", item, who, got, want)
		}
	}
}

// runsAre fails unless the notice and the freebie of a message are both like this.
func (d *stranged) runsAre(item, message, want string) {
	d.t.Helper()
	for _, kind := range []string{"email", "freebie"} {
		if is := value(d.t, d.s.DB(), "SELECT state || ' ' || why || ' ' || tries FROM runs WHERE submission_id = ? AND kind = ?", message, kind); is != want {
			d.t.Errorf("%s the %s is %q, want %q", item, kind, is, want)
		}
	}
}

// TestAPasswordThatIsWrongForAWhileLosesNoEmail: each arrives once when it is right again, with nobody
// pressing anything. A step is tried for some hours. A confirmation is tried three times in eleven
// minutes, whatever the server says (store.SendTries), so it is waited for where it is right by then.
func TestAPasswordThatIsWrongForAWhileLosesNoEmail(t *testing.T) { // ACT-AC12, ACT-R7, E3, E4, E30
	t.Parallel()
	for what, one := range map[string]struct {
		long time.Duration
		all  []string
	}{
		"for an hour":     {time.Hour, []string{theirOwner, theirVisits}},
		"for ten minutes": {10 * time.Minute, []string{theirOwner, theirVisits, theirSignUp}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			onADay(t, func(d *stranged) {
				d.mailSaysAt("AUTH", noLogin)
				form, message, list := d.owesThree()
				d.runsAre("ACT-AC12 after the first try", message, "waits  1")
				if owed := value(d.t, d.s.DB(), "SELECT confirm_owed FROM waitlist_entries WHERE waitlist_id = ?", list); owed != "1" {
					d.t.Errorf("ACT-AC12 of the confirmation %s are owed, want 1", owed)
				}
				page := d.whatHappened(form, message)
				if n := strings.Count(page.words, loginIsNo); n != 2 {
					d.t.Errorf("ACT-AC12 the message says %q, want %q of the notice and of the freebie", page.words, loginIsNo)
				}
				if strings.Contains(page.body, itsPassword) || strings.Contains(page.body, itsLogin) {
					d.t.Errorf("ACT-R5 the message has the login or its password on its page: %q", page.words)
				}

				d.goesOn(one.long)
				d.eachHas("ACT-AC12 while the password is wrong", 0, one.all...)
				d.mailSaysAt("", "")
				d.goesOn(2 * time.Hour)
				d.eachHas("ACT-AC12 once it is right again", 1, one.all...)
				if len(one.all) == 3 {
					d.isOnTheList("ACT-AC12", list)
				}
				if is := value(d.t, d.s.DB(), "SELECT group_concat(DISTINCT state) FROM runs WHERE submission_id = ?", message); is != "done" {
					d.t.Errorf("ACT-AC12 its steps are %s, want done", is)
				}
				d.goesOn(24 * time.Hour)
				d.eachHas("ACT-AC12 a day later", 1, one.all...)
			}, logsIn)
		})
	}
}

// TestATestSaysWhatTheServerSaidOfTheLogin, as it did before: whoever presses "Send a test" on an install
// reads it all, there and then.
func TestATestSaysWhatTheServerSaidOfTheLogin(t *testing.T) { // ACT-AC3, E60
	t.Parallel()
	onADay(t, func(d *stranged) {
		d.mailSaysAt("AUTH", "535 5.7.8 wrong")
		aForm(d.t, d.s, "f1", "Quote request")
		said := notices(plainly(d.v.lands(d.v.press(d.v.adds("f1", kindNamed(store.StepEmail)), sendATest, typing{"To": "typed@boxworks.example"}))))
		if !strings.Contains(said, notArrived) || !strings.Contains(said, `the mail server refused the login: 535 "5.7.8 wrong"`) {
			d.t.Errorf("ACT-AC3 a test says %q, want that it did not arrive and what the server said", said)
		}
	}, logsIn)
}

// TestAServerThatNeverLetsUsSendIsAskedFiveTimes: it takes no email of ours at all. After the fifth try
// the notice and the freebie wait for somebody who sends them again, as after a server that was away.
func TestAServerThatNeverLetsUsSendIsAskedFiveTimes(t *testing.T) { // ACT-AC12, ACT-AC13, E4
	t.Parallel()
	onADay(t, func(d *stranged) {
		d.mailSaysAt("MAIL", "553 5.7.1 not from here")
		form, message, _ := d.owesThree()
		d.goesOn(24 * time.Hour)
		d.eachHas("ACT-AC12 while it takes none", 0, theirOwner, theirVisits)
		d.runsAre("ACT-AC12 after a day", message, fmt.Sprint("failed ", store.WhyTries, " ", store.RunTries))

		d.mailSaysAt("", "")
		for what, again := range map[string]*formOn{
			"the notice":  d.whatHappened(form, message).lineOf(d.t, "ACT-AC13", 1, 2).again,
			"the freebie": d.line("ACT-AC13", form).again,
		} {
			if again == nil {
				d.t.Errorf("ACT-AC13 %s has no button to send it again", what)
				continue
			}
			d.v.post(again.action, again.values)
			synctest.Wait()
		}
		d.eachHas("ACT-AC13 sent again,", 1, theirOwner, theirVisits)
	}, logsIn)
}

func (d *stranged) whatHappened(form, message string) happened {
	d.t.Helper()
	return happenedOn(mainOf(must(d.t, d.v.get("/admin/forms/"+form+"/submissions/"+message), http.StatusOK)))
}
