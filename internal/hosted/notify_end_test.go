package hosted

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
)

// The no of an address outside of an organization, here by itself (T45 of phase 4; ACT-R22, design
// E13 and E41): which link its emails are given, and what is asked of it after a no. How it goes
// together is in hosted_notify_end_test.go.

// endOf is an address that says yes, and the key of the link that ends its emails.
func (y *yeses) endOf(address string) (key string) {
	y.t.Helper()
	y.saysYes(y.link(address))
	key, err := y.main.NoticeEndKey(y.id, address)
	y.must(err)
	return key
}

// used is how many emails are counted once all that goes on is done.
func (y *yeses) used() int {
	y.t.Helper()
	y.waits()
	n, err := y.main.EmailsUsed(y.id)
	y.must(err)
	return n
}

func TestWhichLinkAnEmailIsGiven(t *testing.T) { // ACT-R22, ACT-AC47
	t.Parallel()
	y, k := newYeses(t), &twoKinds{}
	y.saysYes(y.link(outside))
	now := y.now().Add(time.Second)
	given := func(to string) string {
		t.Helper()
		if _, err := y.mailed(k, to, now); err != nil || len(k.ends) != 1 {
			t.Fatalf("ACT-R22 to %s went %q, %v, want one", to, k.went, err)
		}
		return k.ends[0]
	}
	first := given(outside)
	if !regexp.MustCompile(`/notify/end/[A-Za-z0-9_-]{22,}$`).MatchString(first) {
		t.Errorf("ACT-AC47 the email is given the link %q", first)
	}
	if again := given(strings.ToUpper(outside)); again != first {
		t.Errorf("ACT-R22 in capitals the address is given the link %q, and before %q", again, first)
	}
	if ours := given("mia@people.example"); ours != "" {
		t.Errorf("ACT-R22 the email to a member is given the link %q", ours)
	}
	if key, err := y.main.NoticeEndKey(y.id, outside); err != nil || !strings.HasSuffix(first, "/"+key) {
		t.Errorf("ACT-R22 the link is %q, and the key of the address %q, %v", first, key, err)
	}
}

// TestAnEmailWhoseLinkCanNotBeStoredWaits: each question of the first email to an address, for which
// the link is made, is refused in its turn. None goes without its link, it is held back and said
// once, and it goes afterwards.
func TestAnEmailWhoseLinkCanNotBeStoredWaits(t *testing.T) { // ACT-R22, E13
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	y, k := newYeses(t), &twoKinds{}
	q := dbfail.Watch(t, y.main.DB())
	refused := 0
	for n := 1; ; n++ {
		to := fmt.Sprintf("zz-%d@lind.example", n) // which has no link yet
		var used int
		q.Unwatched(func() { y.saysYes(y.link(to)); used = y.used() })
		now := y.now().Add(time.Second)
		var went string
		var err error
		var all int
		said := ownprocess.Logged(func() {
			all = q.During(func(at int) bool { return at == n }, func() { went, err = y.mailed(k, to, now) })
		})
		if all < n { // nothing was refused
			if err != nil || len(k.ends) != 1 || k.ends[0] == "" {
				t.Errorf("ACT-R22 with nothing refused went %q with the links %q, %v", went, k.ends, err)
			}
			break
		}
		refused++
		if went != "" || !errors.Is(err, handler.ErrHeldBack) {
			t.Errorf("E13 with question %d of the first email refused went %q, %v, want none and that it is held back", n, went, err)
		}
		q.Unwatched(func() {
			if now := y.used(); now != used {
				t.Errorf("E13 with question %d refused %d emails are counted, and before %d", n, now, used)
			}
		})
		if strings.Count(said, "\n") != 1 || strings.Contains(said, to) || strings.Contains(said, "/notify/") {
			t.Errorf("E13 with question %d refused the log says, want one line without the address or a link:\n%s", n, said)
		}
		if went, err := y.mailed(k, to, now); err != nil || went == "" || k.ends[0] == "" {
			t.Errorf("E13 after question %d was refused once went %q with the links %q, %v, want one with its link", n, went, k.ends, err)
		}
	}
	if refused < 4 { // the plan, the address, the name, and the link
		t.Errorf("only %d questions were refused, so this tests little", refused)
	}
}

// TestWhatIsAskedOfAnAddressThatSaidNo: the pages are told so, nothing asks it by itself, and an
// email is left out for that and takes none of the plan's.
func TestWhatIsAskedOfAnAddressThatSaidNo(t *testing.T) { // ACT-R22, E41
	t.Parallel()
	y, k := newYeses(t), &twoKinds{}
	key := y.endOf(outside)
	used, err := y.main.EmailsUsed(y.id)
	y.must(err)
	_, err = y.main.SayNo(key)
	y.must(err)
	y.is("after the no", handler.Consent{Address: outside, Needed: true, SaidNo: true})
	now := y.now().Add(time.Minute)
	y.gets("after the no", outside, now, false)

	var left handler.LeftOut
	went, err := y.mailed(k, outside, now)
	if went != "" || !errors.As(err, &left) || left.Reason != store.WhySaidNo || left.Said == "" {
		t.Errorf("ACT-R22 after the no went %q, %v, want none, left out as %q, with a sentence", went, err, store.WhySaidNo)
	}
	if now, err := y.main.EmailsUsed(y.id); err != nil || now != used {
		t.Errorf("ACT-R22 the email that was left out is counted: %d, %v, and before %d", now, err, used)
	}
	had := y.mails()
	for range 3 {
		if answer, whom := y.Ask(outside, y.by, false); answer != handler.NoLink || whom != "" {
			t.Errorf("ACT-R22 a save asks an address that said no: %d of %q, want that no link is due", answer, whom)
		}
	}
	y.waits()
	if n := y.mails() - had; n != 0 {
		t.Errorf("ACT-R22 %d links went by themselves", n)
	}
	link := y.link(outside) // the button
	y.is("while the link of the button is out", handler.Consent{Address: outside, Needed: true, SaidNo: true, LinkOut: true, AskAgain: y.tomorrow()})
	y.saysYes(link)
	y.is("after the new yes", handler.Consent{Address: outside})
	if _, err := y.mailed(k, outside, y.now().Add(time.Minute)); err != nil || !slices.ContainsFunc(k.ends, func(one string) bool { return strings.HasSuffix(one, "/"+key) }) {
		t.Errorf("ACT-R22 after the new yes the email has the links %q, %v, want the one of before", k.ends, err)
	}
}

// TestWhoLeftWhileTheirEmailWasCountedGetsNone: the count waits its turn behind other writes, and so
// behind the one that takes a member out. The email is left out as any to an address without a yes,
// and is not counted. Whoever is still in the organization gets it, also at an address from before.
func TestWhoLeftWhileTheirEmailWasCountedGetsNone(t *testing.T) { // ORG-R20, ORG-AC36, ORG-AC14
	t.Parallel()
	const mia, itsMia = "mia@people.example", "(SELECT id FROM users WHERE username = 'mia@people.example' COLLATE NOCASE)"
	for what, tc := range map[string]struct {
		meanwhile string
		gets      bool
	}{
		"is removed":            {"DELETE FROM members WHERE user_id = " + itsMia, false},
		"deletes their account": {"DELETE FROM users WHERE id = " + itsMia, false},
		"takes another address": {"UPDATE users SET username = 'mia2@people.example' WHERE id = " + itsMia, true},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			y, k := newYeses(t), &twoKinds{}
			used := y.used()
			dbfail.WhenCounted(t, y.main.DB(), tc.meanwhile)
			went, err := y.mailed(k, mia, y.now())
			if _, err := y.main.GetUserByUsername(mia); tc.gets && err == nil {
				t.Fatal("the address is as it was, so this tests nothing")
			}
			if stands, err := y.main.NoticeAddress(y.id, mia); err != nil || stands.Own != tc.gets {
				t.Fatalf("after it the address stands as %+v, %v, want it of the organization: %v", stands, err, tc.gets)
			}
			if tc.gets {
				if err != nil || went != "the one for its people to "+mia+" of m" {
					t.Errorf("ORG-R20 to a member who %s went %q, %v, want the one for its people", what, went, err)
				}
				if now := y.used(); now != used+1 {
					t.Errorf("ORG-R20 %d emails are counted, and before %d, want one more", now, used)
				}
				return
			}
			var left handler.LeftOut
			if went != "" || !errors.As(err, &left) || left.Reason != store.WhyNotAgreed {
				t.Errorf("ORG-R20 to a member who %s went %q, %v, want none, left out as %q", what, went, err, store.WhyNotAgreed)
			}
			if now := y.used(); now != used {
				t.Errorf("ORG-R20 the email that did not go is counted: %d, and before %d", now, used)
			}
		})
	}
}
