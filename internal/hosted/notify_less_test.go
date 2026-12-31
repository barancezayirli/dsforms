package hosted

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/store"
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
	// Nobody can send it again, and its page asks for nothing.
	for _, method := range []string{"GET", "POST"} {
		status, page := y.reads(method, last, nil)
		if status != http.StatusOK || !strings.Contains(page, "This link is too old") || !strings.Contains(page, "It worked for 7 days.") || strings.Contains(page, "Ask ") || strings.Contains(page, "again") {
			t.Errorf("LCH-R19 %s of the third link, once it is too old, answers %d: %q; want that it worked for 7 days, and nothing to ask for", method, status, page)
		}
	}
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

// TestTheLinkBeforeTheLastCanBeSentAgain: its page names who can, as that of any that is too old.
func TestTheLinkBeforeTheLastCanBeSentAgain(t *testing.T) { // LCH-R19, ORG-AC36
	t.Parallel()
	y := newYeses(t)
	y.saysNo(outside)
	for range 2 {
		link := y.link(outside)
		y.later(inviteLife)
		y.tells("GET", link, "This link is too old", "It worked for 7 days. Ask Acme to send it again.")
	}
}

// TestAnotherSpellingOfAnAddressThatSaidNo: a save asks it nothing, and the button is that of the mailbox.
// One that said yes keeps its emails.
func TestAnotherSpellingOfAnAddressThatSaidNo(t *testing.T) { // LCH-R19, LCH-AC18, ACT-R22
	t.Parallel()
	y, k := newYeses(t), &twoKinds{}
	const tagged, agreed = "sales+news@lind.example", "sales+orders@lind.example" // outside is sales@lind.example
	y.saysYes(y.link(agreed))
	y.saysNo(outside)
	y.later(time.Minute)
	if went, err := y.mailed(k, agreed, y.now()); err != nil || went == "" {
		t.Errorf("LCH-R19 to a spelling that said yes went %q, %v after the no of another, want its email", went, err)
	}
	y.is("of the spelling that said yes", handler.Consent{Address: agreed})
	var left handler.LeftOut
	if went, err := y.mailed(k, tagged, y.now()); went != "" || !errors.As(err, &left) || left.Reason != store.WhySaidNo {
		t.Errorf("LCH-R19 to another spelling without a yes went %q, %v, want none, left out as %q", went, err, store.WhySaidNo)
	}

	stands := handler.Consent{Address: tagged, Needed: true, SaidNo: true}
	y.is("of another spelling", stands)
	had := y.mails()
	if answer, whom := y.Ask(tagged, y.by, false); answer != handler.NoLink || whom != "" {
		t.Errorf("LCH-R19 a save asks another spelling: %d of %q, want that no link is due", answer, whom)
	}
	y.waits()
	if n := y.mails() - had; n != 0 {
		t.Errorf("LCH-R19 %d links went by themselves to another spelling", n)
	}
	// The emails of the day are those of the mailbox too, so the days are apart.
	for n := range 3 {
		y.later(24*time.Hour + time.Minute)
		y.link([]string{tagged, outside, tagged}[n])
		y.asksNot("after a link to one of two spellings", 1)
		if answer, whom := y.Ask(tagged, y.by, true); answer != handler.NotAskedNow || whom != tagged {
			t.Errorf("LCH-R19 after a link to one of two spellings the button answers %d of %q, want that %s is not asked now", answer, whom, tagged)
		}
	}
	y.later(inviteLife)
	stands.NeverAgain = true
	y.is("after three links to both", stands)
	ended, err := y.a.EndedAmong(y.b, y.id)([]string{tagged, agreed, outside})
	if err != nil || len(ended) != 2 || !ended[tagged].NeverAgain || !ended[outside].NeverAgain {
		t.Errorf("LCH-R19 of the three spellings a list is told %+v, %v; want that two said no and are asked no more", ended, err)
	}
}

// TestAnAddressThatCanNotBeAskedGetsNothing: neither one that is refused as no text, which a mail server may take all
// the same, nor another way to write one that said no.
func TestAnAddressThatCanNotBeAskedGetsNothing(t *testing.T) { // LCH-R19, ORG-R20, ORG-AC36
	t.Parallel()
	y, k := newYeses(t), new(twoKinds)
	key := y.endOf("jane@gmail.com")
	y.later(time.Minute)
	if went, err := y.mailed(k, "jane@gmail.com", y.now()); err != nil || went == "" {
		t.Fatalf("ORG-R20 to an address that said yes went %q, %v", went, err)
	}
	_, err := y.main.SayNo(key)
	y.must(err)
	for _, to := range []string{"a\xffb@x.example", "jane@\uff47mail.com", "jane@g\ufe0fmail.com", "jane@gmail.com"} {
		went, err := y.mailed(k, to, y.now())
		var left handler.LeftOut
		if went != "" || !errors.As(err, &left) {
			t.Errorf("ORG-R20 to %+q, which has said no yes, went %q, %v, want none", to, went, err)
		}
	}
}
