package hosted

import (
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
)

// After a no an address is asked less (T73 of phase 6; ready-to-launch.md R19 and AC18, design E41 of
// phase 4): what the button answers, what the pages are told, and what the mail server has to do with
// it. The count itself is in internal/service/notice_asking_test.go.

// saysNo has an address say yes, and then no.
func (y *yeses) saysNo(address string) {
	y.t.Helper()
	_, err := y.main.SayNo(y.endOf(address))
	y.must(err)
}

// tomorrow is when an address may be asked again that was asked now. A moment is kept to the second.
func (y *yeses) tomorrow() time.Time { return y.now().Truncate(time.Second).Add(24 * time.Hour) }

// asksNot presses the button so many times, and no link goes for the no.
func (y *yeses) asksNot(when string, times int) {
	y.t.Helper()
	had := y.mails()
	for range times {
		if answer, whom := y.Ask(outside, y.by, true); answer != handler.NotAskedNow || whom != outside {
			y.t.Errorf("LCH-R19 %s the button answers %d of %q, want %d of %q", when, answer, whom, handler.NotAskedNow, outside)
		}
	}
	y.waits()
	if n := y.mails() - had; n != 0 {
		y.t.Errorf("LCH-R19 %s %d links went, want none", when, n)
	}
}

func TestAfterANoTheButtonAsksOnceADayAndThreeTimes(t *testing.T) { // LCH-R19, LCH-AC18
	t.Parallel()
	y := newYeses(t)
	y.saysNo(outside)
	stands := handler.Consent{Address: outside, Needed: true, SaidNo: true}
	y.is("after the no", stands)

	y.link(outside)
	stands.LinkOut, stands.AskAgain = true, y.tomorrow()
	y.is("after the first link", stands)
	// What does not go takes none of the links that an organization and a person have in a day.
	y.asksNot("right after the first link", invitesInADay+1)
	y.link("other@lind.example")
	y.later(24*time.Hour - time.Minute)
	y.asksNot("a minute before the day is over", 1)
	y.is("a minute before the day is over", stands)
	y.later(time.Minute)
	stands.AskAgain = time.Time{}
	y.is("a day after the first link", stands)

	y.link(outside)
	y.later(24 * time.Hour)
	last := y.link(outside)
	stands.NeverAgain = true
	y.is("after the third link", stands)
	y.asksNot("after the third link", 1)
	y.later(24 * time.Hour)
	y.asksNot("a day after the third link", 1)
	y.is("a day after the third link", stands)
	y.tells("GET", last, "Get the new messages of Acme?")

	y.later(inviteLife)
	stands.LinkOut = false
	y.is("once the third link is too old", stands)
	y.later(366 * 24 * time.Hour)
	y.asksNot("a year later", 1)
	y.is("a year later", stands)
	if answer, whom := y.Ask(outside, y.by, false); answer != handler.NoLink || whom != "" {
		t.Errorf("LCH-R19 a save after three links answers %d of %q, want that no link is due", answer, whom)
	}
}

// TestAYesToTheThirdLinkBeginsAnew.
func TestAYesToTheThirdLinkBeginsAnew(t *testing.T) { // LCH-R19, LCH-AC18
	t.Parallel()
	y := newYeses(t)
	y.saysNo(outside)
	var last string
	for range 3 {
		y.later(24 * time.Hour)
		last = y.link(outside)
	}
	y.is("before the yes", handler.Consent{Address: outside, Needed: true, SaidNo: true, LinkOut: true, NeverAgain: true})
	y.saysYes(last)
	y.is("after the yes", handler.Consent{Address: outside})
	key, err := y.main.NoticeEndKey(y.id, outside)
	y.must(err)
	_, err = y.main.SayNo(key)
	y.must(err)
	y.is("after another no", handler.Consent{Address: outside, Needed: true, SaidNo: true})
	y.link(outside)
}

// neverSaid is what a mailer says of an email that was handed over and never confirmed.
type neverSaid struct{}

func (neverSaid) Error() string       { return "zz-no answer" }
func (neverSaid) Unconfirmed() string { return "zz-no answer" }

// TestOnlyALinkThatWentIsCounted: not one that the mail server refused, and one of which it never said
// whether it took it. While one is on its way, no other goes.
func TestOnlyALinkThatWentIsCounted(t *testing.T) { // LCH-R19
	t.Parallel()
	y := newYeses(t)
	y.saysNo(outside)
	y.a.Mailer = y.asking.mail
	presses := func() {
		t.Helper()
		if answer, _ := y.Ask(outside, y.by, true); answer != handler.LinkSent {
			t.Fatalf("LCH-R19 the button answers %d, want that a link goes out", answer)
		}
		<-y.asking.mail.asked
	}
	stands := handler.Consent{Address: outside, Needed: true, SaidNo: true}
	for range 4 {
		presses()
		on := stands
		on.LinkOut, on.AskAgain = true, y.tomorrow()
		y.is("while the link is on its way", on)
		if answer, _ := y.Ask(outside, y.by, true); answer != handler.NotAskedNow {
			y.asking.mail.says <- errRefused // to the first, and below to the one that should not be
			y.answered(errRefused)
			t.Fatalf("LCH-R19 while a link is on its way the button answers %d, want that none goes now", answer)
		}
		y.answered(errRefused)
		no := stands
		no.Failed = true
		y.is("after a link that was refused", no)
	}
	presses()
	y.answered(neverSaid{})
	stands.LinkOut, stands.AskAgain = true, y.tomorrow()
	y.is("after a link that may have arrived", stands)
	y.a.Mailer = y.box
	y.asksNot("after a link that may have arrived", 1)
	for range 2 {
		y.later(24 * time.Hour)
		y.link(outside)
	}
	y.later(24 * time.Hour)
	y.asksNot("after that link and two more", 1)
}

// TestTwoOwnersPressAtOnce: one link goes, and the other is told that none does.
func TestTwoOwnersPressAtOnce(t *testing.T) { // LCH-R19
	t.Parallel()
	for range 5 {
		y := newYeses(t)
		y.saysNo(outside)
		had := y.mails()
		var got [2]handler.LinkAnswer
		var all sync.WaitGroup
		begin := make(chan struct{})
		for n, by := range []string{y.by, "another-owner"} {
			all.Go(func() {
				<-begin
				got[n], _ = y.Ask(outside, by, true)
			})
		}
		close(begin)
		all.Wait()
		y.waits()
		if n := y.mails() - had; n != 1 || got != [2]handler.LinkAnswer{handler.LinkSent, handler.NotAskedNow} && got != [2]handler.LinkAnswer{handler.NotAskedNow, handler.LinkSent} {
			t.Errorf("LCH-R19 two who press at once are answered %d, and %d links went; want one sent and one not", got, n)
		}
	}
}

// TestTheEmailsOfTheDayHoldBackAnAddressThatSaidNoToo, and what they hold back is not counted.
func TestTheEmailsOfTheDayHoldBackAnAddressThatSaidNoToo(t *testing.T) { // LCH-R19, ORG-AC36, design E17
	t.Parallel()
	y := newYeses(t)
	for range usedToday - 1 {
		y.link(outside)
	}
	y.saysNo(outside) // to the last of the day
	for range 4 {
		if answer, whom := y.Ask(outside, y.by, true); answer != handler.NoMoreLinks || whom != outside {
			t.Errorf("ORG-AC36 after a no on a day with all its emails the button answers %d of %q, want that it got them", answer, whom)
		}
	}
	y.is("after presses for which no email was left", handler.Consent{Address: outside, Needed: true, SaidNo: true})
	for range 3 {
		y.later(24*time.Hour + time.Minute)
		y.link(outside)
	}
	y.later(24*time.Hour + time.Minute)
	y.asksNot("after three links on the days after", 1)
}
