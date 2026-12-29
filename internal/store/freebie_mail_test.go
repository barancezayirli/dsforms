package store

import (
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
