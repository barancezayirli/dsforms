package store

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// The claim of the run of a freebie, its keys, "Send again" and who got it (T42 of phase 4).

// emailRun is the run of the freebie's email of a message.
func (b *box) emailRun(id string) (run string) {
	b.t.Helper()
	if err := b.DB().QueryRow("SELECT id FROM runs WHERE submission_id = ? AND step_id = ?", id, StepFreebie).Scan(&run); err != nil {
		b.t.Fatal(err)
	}
	return run
}

func (b *box) asked(id, email string) {
	b.t.Helper()
	b.must(second(b.TakeSubmission(Submission{ID: id, FormID: "f1", RawData: `{"name":"Elif","email":"` + email + `"}`, CreatedAt: b.now}, b.limits(9, 9))))
}

// claims has the run of a message's email claimed, and sends it where that is mine.
func (b *box) claimsGift(id string) bool {
	b.t.Helper()
	_, _, mine, err := b.ClaimRun(b.emailRun(id), b.now)
	b.must(err)
	if mine {
		if _, err := b.EmailKey(id); err != nil {
			b.t.Fatal(err)
		}
		b.must(b.RunDone(b.emailRun(id), "", b.now))
	}
	return mine
}

func (b *box) lines() []GiftLine {
	b.t.Helper()
	lines, _, err := b.GiftLines("f1", 0, 10, b.now)
	b.must(err)
	return lines
}

func TestOneBoxGetsAFreebieOnceWhileItsKeyWorks(t *testing.T) { // ACT-AC36
	t.Parallel()
	b, _ := inFile(t)
	b.gives("f1", "list.pdf", []byte("a list"))
	b.asked("first", "elif@example.com")
	b.asked("second", "Elif+x@Example.com")
	if b.claimsGift("second") {
		t.Error("ACT-AC36 the later of two that wait is claimed")
	}
	if !b.claimsGift("first") {
		t.Fatal("ACT-AC36 the earlier of two that wait is not claimed")
	}
	key, err := b.EmailKey("first")
	b.must(err)
	g, err := b.Gift("f1", key)
	if page, _ := b.GiftOf("first"); err != nil || g.SubmissionID != "first" || page.Key == key {
		t.Errorf("E33 the email's key opens %+v, %v, and is that of the page: %v", g, err, page.Key == key)
	}
	b.now = b.now.Add(GiftFor - time.Hour)
	b.asked("third", "elif@example.com")
	if b.claimsGift("third") {
		t.Error("ACT-AC36 one asks again while the key works, and is sent a second email")
	}
	b.now = b.now.Add(2 * time.Hour)
	b.asked("fourth", "elif@example.com")
	if !b.claimsGift("fourth") {
		t.Error("ACT-AC36 one asks again after the key's end, and is sent nothing")
	}
	if lines := b.lines(); len(lines) != 1 || lines[0].Run.State != RunIsDone || lines[0].Again {
		t.Errorf("ACT-AC38 of one box the lines are %+v, want one, that was sent", lines)
	}
}

func TestSendAgainIsOneTryOfWhatDidNotGo(t *testing.T) { // ACT-AC38, E33
	t.Parallel()
	b, _ := inFile(t)
	b.gives("f1", "list.pdf", []byte("a list"))
	b.asked("m1", "elif@example.com")
	again := func(id string) bool {
		t.Helper()
		_, ok, err := b.SendFreebieAgain("f1", id, b.now)
		b.must(err)
		return ok
	}
	if again("m1") {
		t.Error("ACT-AC38 one that waits is sent again")
	}
	run := b.emailRun("m1")
	_, _, _, err := b.ClaimRun(run, b.now)
	b.must(err)
	first, err := b.EmailKey("m1")
	b.must(err)
	b.must(b.RunFailed(run, WhyRefused, "", b.now, time.Time{}))
	if lines := b.lines(); len(lines) != 1 || !lines[0].Again || lines[0].Run.State != RunFails {
		t.Fatalf("ACT-AC38 the line of what failed is %+v, want one with its button", lines)
	}
	b.now = b.now.Add(GiftFor + time.Hour)
	if _, ok, err := b.SendFreebieAgain("another", "m1", b.now); err != nil || ok {
		t.Errorf("ACT-AC38 at another form it is sent again: %v, %v", ok, err)
	}
	if !again("m1") || again("m1") {
		t.Fatal("ACT-AC38 pressed twice, want the first to count and not the second")
	}
	key, err := b.EmailKey("m1")
	b.must(err)
	if g, err := b.Gift("f1", key); err != nil || key == first || !g.Until.Equal(b.now.Add(GiftFor).Truncate(time.Second)) {
		t.Errorf("E33 the key after \"Send again\" is new: %v, and works until %v, %v", key != first, g.Until, err)
	}
	claimed, _, mine, err := b.ClaimRun(run, b.now)
	b.must(err)
	if !mine || claimed.Tries < RunTries {
		t.Errorf("ACT-AC38 the run is claimed: %v, with %d tries, want the last of all", mine, claimed.Tries)
	}
}

func TestWhatIsLetInLaterWorksFromThen(t *testing.T) { // ACT-AC35, E29
	t.Parallel()
	b, _ := inFile(t)
	b.gives("f1", "list.pdf", []byte("a list"))
	b.asked("m1", "elif@example.com")
	b.must(second(b.HoldByHand("m1", "ada", b.limits(9, 9))))
	if lines := b.lines(); len(lines) != 0 {
		t.Errorf("ACT-AC38 a held message has the lines %+v", lines)
	}
	b.now = b.now.Add(9 * 24 * time.Hour)
	b.release(9, "m1")
	g, err := b.GiftOf("m1")
	b.must(err)
	if !g.Until.Equal(b.now.Add(GiftFor).Truncate(time.Second)) {
		t.Errorf("E29 let in nine days later it works until %v, want 30 days from then", g.Until)
	}
}

// TestAnEmailTriedBeforeItsMessageWasSpamWorksFromThen: its key was made by that try, and is the one in the
// email that goes once the message is let in.
func TestAnEmailTriedBeforeItsMessageWasSpamWorksFromThen(t *testing.T) { // ACT-AC35, E29
	t.Parallel()
	b, _ := inFile(t)
	b.gives("f1", "list.pdf", []byte("a list"))
	b.asked("m1", "elif@example.com")
	run := b.emailRun("m1")
	if _, _, mine, err := b.ClaimRun(run, b.now); err != nil || !mine {
		t.Fatalf("the email is tried: %v, %v", mine, err)
	}
	tried, err := b.EmailKey("m1")
	b.must(err)
	b.must(b.RunFailed(run, WhyTries, "", b.now, b.now.Add(time.Hour)))
	b.must(second(b.HoldByHand("m1", "ada", b.limits(9, 9))))
	b.now = b.now.Add(9 * 24 * time.Hour)
	b.release(9, "m1")
	if !b.claimsGift("m1") {
		t.Fatal("ACT-AC35 let in, its email does not go")
	}
	key, err := b.EmailKey("m1")
	b.must(err)
	if key != tried {
		t.Error("ACT-AC35 let in, its email has another key than the one that was tried")
	}
	if g, err := b.Gift("f1", key); err != nil || !g.Until.Equal(b.now.Add(GiftFor).Truncate(time.Second)) {
		t.Errorf("ACT-AC35 the key of the email works until %v, %v, want 30 days from when its message was let in", g.Until, err)
	}
}

func TestSendAgainSendsNothingToABoxThatHasItSince(t *testing.T) { // ACT-AC36, ACT-AC38
	t.Parallel()
	b, _ := inFile(t)
	b.gives("f1", "list.pdf", []byte("a list"))
	b.asked("m1", "elif@example.com")
	run := b.emailRun("m1")
	_, _, _, err := b.ClaimRun(run, b.now)
	b.must(err)
	b.must(b.RunFailed(run, WhyRefused, "", b.now, time.Time{}))
	b.asked("m2", "elif@example.com")
	if !b.claimsGift("m2") {
		t.Fatal("ACT-AC36 one asks again after an email that failed, and is sent nothing")
	}
	if _, ok, err := b.SendFreebieAgain("f1", "m1", b.now); err != nil || ok {
		t.Errorf("ACT-AC38 the one that failed is sent again: %v, %v", ok, err)
	}
	if lines := b.lines(); len(lines) != 1 || lines[0].Run.SubmissionID != "m2" || lines[0].Again {
		t.Errorf("ACT-AC38 the lines are %+v, want one, of the email that went", lines)
	}
}

// fails has the email of a message tried, and given up.
func (b *box) fails(id string) {
	b.t.Helper()
	_, _, mine, err := b.ClaimRun(b.emailRun(id), b.now)
	b.must(err)
	if !mine {
		b.t.Fatalf("the email of %s is not to be tried", id)
	}
	b.must(b.RunFailed(b.emailRun(id), WhyTries, "", b.now, time.Time{}))
}

// again is "Send again" for a message.
func (b *box) again(id string) bool {
	b.t.Helper()
	_, ok, err := b.SendFreebieAgain("f1", id, b.now)
	b.must(err)
	return ok
}

// button is the message that the button of the one line of "Who got it" sends to again, "" for none.
func (b *box) button() string {
	b.t.Helper()
	lines := b.lines()
	if len(lines) != 1 {
		b.t.Fatalf("ACT-AC38 one person has the lines %+v, want one", lines)
	}
	if !lines[0].Again {
		return ""
	}
	return lines[0].Run.SubmissionID
}

func TestOneMailboxAtGmailGetsAFreebieOnce(t *testing.T) { // ACT-AC36
	t.Parallel()
	b, _ := inFile(t)
	b.gives("f1", "list.pdf", []byte("a list"))
	var got []string
	for i, address := range []string{"elifdemir@gmail.com", "elif.demir@gmail.com", "e.lifdemir@googlemail.com", "elif.demir+x@gmail.com", "elif.demir@example.com", "elifdemir@example.com"} {
		id := string(rune('a' + i))
		b.asked(id, address)
		if g, err := b.GiftOf(id); err != nil || g.Email != address {
			t.Errorf("ACT-AC34 %q is kept as %q, %v, want it as typed", address, g.Email, err)
		}
		if b.claimsGift(id) {
			got = append(got, address)
		}
	}
	if want := []string{"elifdemir@gmail.com", "elif.demir@example.com", "elifdemir@example.com"}; !slices.Equal(got, want) {
		t.Errorf("ACT-AC36 the freebie goes to %q, want one email to each person: %q", got, want)
	}
	if lines := b.lines(); len(lines) != 3 {
		t.Errorf("ACT-AC38 three people have the lines %+v", lines)
	}
}

// TestWhoHasItNoMoreCanBeSentItAgain: the email of a second message is left out, since the first has it.
// Whether that still is so is asked as "Send again" is pressed, and as the line is made.
func TestWhoHasItNoMoreCanBeSentItAgain(t *testing.T) { // ACT-AC36, ACT-AC38
	t.Parallel()
	leftOut := func(t *testing.T) *box {
		b, _ := inFile(t)
		b.gives("f1", "list.pdf", []byte("a list"))
		b.asked("first", "elif@example.com")
		b.asked("second", "elif@example.com")
		if b.claimsGift("second") {
			t.Fatal("the second is sent, so this tests nothing")
		}
		return b
	}
	deleted := func(b *box) { b.must(second(b.DB().Exec("DELETE FROM submissions WHERE id = 'first'"))) }
	spam := func(b *box) { b.must(second(b.HoldByHand("first", "ada", b.limits(9, 9)))) }
	sent := func(b *box) {
		if !b.claimsGift("first") {
			b.t.Fatal("the first is not sent")
		}
	}
	for name, tc := range map[string]struct {
		first func(b *box)
		again bool
	}{
		"the first waits":                    {func(*box) {}, false},
		"the first was sent":                 {sent, false},
		"the first failed for good":          {func(b *box) { b.fails("first") }, true},
		"the first failed and was deleted":   {func(b *box) { b.fails("first"); deleted(b) }, true},
		"the first failed and is spam":       {func(b *box) { b.fails("first"); spam(b) }, true},
		"the first was deleted as it waited": {deleted, true},
		"the first was spam as it waited": {func(b *box) {
			spam(b)
			if b.claimsGift("first") {
				b.t.Fatal("spam is sent")
			}
		}, true},
		"the first was sent and then deleted": {func(b *box) { sent(b); deleted(b) }, true},
		"the first was sent and is spam":      {func(b *box) { sent(b); spam(b) }, false},
	} {
		for _, at := range []string{"its message", "its line"} {
			t.Run(name+", at "+at, func(t *testing.T) {
				t.Parallel()
				b := leftOut(t)
				tc.first(b)
				on := b.button()
				if (on != "") != tc.again {
					t.Errorf("ACT-AC38 the line's button is for the message %q, want one: %v", on, tc.again)
				}
				if at == "its message" || on == "" {
					on = "second"
				}
				if got := b.again(on); got != tc.again {
					t.Fatalf("ACT-AC38 \"Send again\" sends: %v, want %v", got, tc.again)
				}
				if !tc.again {
					return
				}
				if more := b.button(); more != "" || b.again(on) {
					t.Errorf("ACT-AC38 while that email waits there is a button for %q, or it is sent twice", more)
				}
				if !b.claimsGift(on) {
					t.Fatal("ACT-AC38 the email that was asked for again does not go")
				}
				if more := b.button(); more != "" || b.again("second") {
					t.Errorf("ACT-AC38 once it was sent there is a button for %q, or it is sent twice", more)
				}
			})
		}
	}
	t.Run("the key of the first is over", func(t *testing.T) {
		t.Parallel()
		b := leftOut(t)
		sent(b)
		b.now = b.now.Add(GiftFor + time.Hour)
		if !b.again("second") || !b.claimsGift("second") {
			t.Error("ACT-AC38 \"Send again\" sends nothing")
		}
	})
}

// TestNoTwoEmailsToOnePersonAreUnderWay: the first message was spam as the second came, and is let in while
// the email of the second is being sent. When that one fails, or whoever sent it is gone, the person can
// still get it, once.
func TestNoTwoEmailsToOnePersonAreUnderWay(t *testing.T) { // ACT-AC35, ACT-AC36, ACT-AC38
	t.Parallel()
	underWay := func(t *testing.T) *box {
		b, _ := inFile(t)
		b.gives("f1", "list.pdf", []byte("a list"))
		b.asked("first", "elif@example.com")
		b.must(second(b.HoldByHand("first", "ada", b.limits(9, 9))))
		b.asked("second", "elif@example.com")
		if _, _, mine, err := b.ClaimRun(b.emailRun("second"), b.now); err != nil || !mine {
			t.Fatalf("the second is claimed: %v, %v", mine, err)
		}
		b.release(9, "first")
		return b
	}
	t.Run("it is sent", func(t *testing.T) {
		t.Parallel()
		b := underWay(t)
		b.now = b.now.Add(ClaimedFor - time.Minute)
		if b.claimsGift("first") {
			t.Error("ACT-AC36 a second email goes while the first is under way")
		}
		b.must(second(b.EmailKey("second")))
		b.must(b.RunDone(b.emailRun("second"), "", b.now))
		if on := b.button(); on != "" || b.again("first") || b.again("second") {
			t.Errorf("ACT-AC38 once one was sent there is a button for %q, or one is sent again", on)
		}
	})
	t.Run("it fails", func(t *testing.T) {
		t.Parallel()
		b := underWay(t)
		if b.claimsGift("first") {
			t.Error("ACT-AC36 a second email goes while the first is under way")
		}
		b.must(b.RunFailed(b.emailRun("second"), WhyTries, "", b.now, time.Time{}))
		if b.button() == "" || !b.again("first") || b.again("second") || !b.claimsGift("first") {
			t.Error("ACT-AC38 after the one under way failed the person can't be sent one, or is sent two")
		}
	})
	t.Run("whoever sent it is gone", func(t *testing.T) {
		t.Parallel()
		b := underWay(t)
		b.now = b.now.Add(ClaimedFor + time.Second)
		n := 0
		for _, id := range []string{"first", "second", "first"} {
			if b.claimsGift(id) {
				n++
			}
		}
		if n != 1 {
			t.Errorf("ACT-AC36 once the claim is over %d emails go, want one", n)
		}
	})
}

func TestWhoWasSentItAndIsSpamSinceIsSentNoSecond(t *testing.T) { // ACT-AC35, ACT-AC36
	t.Parallel()
	b, _ := inFile(t)
	b.gives("f1", "list.pdf", []byte("a list"))
	b.asked("first", "elif@example.com")
	if !b.claimsGift("first") {
		t.Fatal("the first is not sent")
	}
	b.must(second(b.HoldByHand("first", "ada", b.limits(9, 9))))
	b.asked("second", "elif@example.com")
	if b.claimsGift("second") {
		t.Error("ACT-AC36 whoever was sent it is sent it once more")
	}
	if on := b.button(); on != "" || b.again("second") {
		t.Errorf("ACT-AC38 there is a button for %q, or it is sent again", on)
	}
}

// TestTheButtonIsThereExactlyWhereItSends: a person asked twice, and whatever became of the first message
// and of the second, the line has its button where "Send again" of one of them sends, and nowhere else. The
// button is for one that sends, and beside it nobody is said to have it already.
func TestTheButtonIsThereExactlyWhereItSends(t *testing.T) { // ACT-AC36, ACT-AC38
	t.Parallel()
	b, _ := inFile(t)
	b.gives("f1", "list.pdf", []byte("a list"))
	became := []struct{ name, run, key string }{ // the key ends then
		{"waits", "state = 'waits'", ""},
		{"is being sent", "state = 'waits', tries = 1, claimed_until = datetime('" + b.now.Format(time.DateTime) + "', '+5 minutes')", "+30 days"},
		{"was sent", "state = 'done'", "+30 days"},
		{"was sent, and its key is over", "state = 'done'", "-1 day"},
		{"failed", "state = 'failed', why = 'tries'", "+30 days"},
		{"was left out for the day", "state = 'left_out', why = 'day'", ""},
		{"was left out as they had it", "state = 'left_out', why = 'has_it'", ""},
	}
	type person struct {
		name     string
		messages []string // those that are in the inbox
	}
	people := map[string]person{}
	comes := func(id, address string, how struct{ name, run, key string }) {
		b.must(second(b.TakeSubmission(Submission{ID: id, FormID: "f1", RawData: `{"email":"` + address + `"}`, CreatedAt: b.now}, b.limits(9999, 9999))))
		b.must(second(b.DB().Exec("UPDATE runs SET " + how.run + " WHERE submission_id = '" + id + "'")))
		if how.key != "" {
			b.must(second(b.DB().Exec("INSERT INTO gift_keys (key, submission_id, until) VALUES (?, ?, datetime(?, ?))", "key-"+id, id, b.now.Format(time.DateTime), how.key)))
		}
	}
	for i, one := range became {
		for j, two := range became {
			for _, first := range []string{"in the inbox", "spam", "deleted", "never there"} {
				if first == "never there" && i > 0 {
					continue
				}
				address := fmt.Sprintf("p%d-%d-%s@example.com", i, j, strings.ReplaceAll(first, " ", ""))
				who := person{name: "the first, " + first + ", " + one.name + "; the second " + two.name}
				if first != "never there" {
					comes("one-"+address, address, one)
				}
				comes("two-"+address, address, two)
				who.messages = []string{"two-" + address}
				switch first {
				case "in the inbox":
					who.messages = append(who.messages, "one-"+address)
				case "spam":
					b.must(second(b.DB().Exec("UPDATE submissions SET is_held = 1 WHERE id = ?", "one-"+address)))
				case "deleted":
					b.must(second(b.DB().Exec("DELETE FROM submissions WHERE id = ?", "one-"+address)))
				}
				people[address] = who
			}
		}
	}
	lines, more, err := b.GiftLines("f1", 0, len(people)+1, b.now)
	b.must(err)
	if len(lines) != len(people) || more {
		t.Fatalf("ACT-AC38 there are %d lines, want one for each of %d", len(lines), len(people))
	}
	buttons := 0
	for _, line := range lines {
		who := people[line.Email]
		if line.Again {
			buttons++
			if line.Run.Why == WhyHasIt {
				t.Errorf("ACT-AC38 %s: beside the button it says that they have it", who.name)
			}
			if !b.again(line.Run.SubmissionID) {
				t.Errorf("ACT-AC38 %s: there is a button, and it sends nothing", who.name)
			}
			continue
		}
		for _, id := range who.messages {
			if b.again(id) {
				t.Errorf("ACT-AC38 %s: there is no button, and %q of the %s sends", who.name, "Send again", id[:3])
			}
		}
	}
	if buttons == 0 || buttons == len(lines) {
		t.Errorf("%d of %d lines have a button, so this tests nothing", buttons, len(lines))
	}
}
