package service_test

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
)

// Answering an invite: by the link, by its id for whoever is signed in with its address, and
// by whoever has no account yet (ORG-D1). Each is one write with the end of the invite.

func TestInvitesAreShownToTheirAddressAlone(t *testing.T) { // ORG-AC10, ORG-AC11
	t.Parallel()
	w := newWorld(t)
	ada, omar, mia := w.account("ada"), w.account("omar"), w.account("mia")
	one, two := w.organization("One", ada), w.organization("Two", omar)
	_, first, err := w.CreateInvite(w.asked(one, ada, "MIA@x.example", service.Admin))
	w.must(err)
	w.now = w.now.Add(time.Minute)
	_, later, err := w.CreateInvite(w.asked(two, omar, "mia@x.example", service.Member))
	w.must(err)
	w.invites(two, omar, "notmia@x.example", service.Member)
	to := func(what, userID string, want ...service.Invite) {
		t.Helper()
		got, err := w.InvitesTo(userID)
		if err != nil || len(got) != len(want) {
			t.Fatalf("ORG-AC10 %s: %+v, %v; want %+v", what, got, err, want)
		}
		for i := range want {
			same(t, "ORG-AC10 "+what, got[i], want[i])
		}
	}
	to("hers", mia.ID, first, later)
	to("of whoever sent one", ada.ID)
	to("of nobody", "nobody")

	// An account that waits has shown nobody that the address is its own.
	waits, link := w.waits("wen@x.example", theirs, day)
	_, forWen, err := w.CreateInvite(w.asked(one, ada, "wen@x.example", service.Member))
	w.must(err)
	to("of an account that waits", waits.ID)
	if _, err := w.JoinInvited(forWen.ID, waits.ID); err == nil {
		t.Error("ORG-AC11 an account whose email is not verified joins")
	}
	_, err = w.Verify(link)
	w.must(err)
	to("as soon as it is verified", waits.ID, forWen)

	_, err = w.TakeBackInvite(one, first.ID, ada.ID)
	w.must(err)
	to("after one was taken back", mia.ID, later)
	w.now = later.Until
	to("when their time is over", mia.ID)
}

// TestAnInvitesIDIsNoLink: it stands in the address of a page, so it is worth nothing to
// anybody but whoever the invite went to.
func TestAnInvitesIDIsNoLink(t *testing.T) { // ORG-AC9, ORG-AC11, ORG-R6
	t.Parallel()
	w := newWorld(t)
	ada, omar, mia := w.account("ada"), w.account("omar"), w.account("mia")
	id := w.organization("Boxworks", ada)
	raw, made, err := w.CreateInvite(w.asked(id, ada, "Mia@x.example", service.Admin))
	w.must(err)
	kept := dbfail.Keep(t, w.DB())
	for what, tc := range map[string]struct{ id, user string }{
		"another's":                   {made.ID, omar.ID},
		"by whoever sent it":          {made.ID, ada.ID},
		"by nobody":                   {made.ID, "nobody"},
		"one that never was":          {"nothing", mia.ID},
		"without an id":               {"", mia.ID},
		"the secret in its place":     {raw, mia.ID},
		"the organization's in place": {id, mia.ID},
	} {
		_, err := w.JoinInvited(tc.id, tc.user)
		is(t, "ORG-AC9 joining "+what, err, service.ErrNotFound)
		is(t, "ORG-AC9 saying no to "+what, w.DeclineInvite(tc.id, tc.user), service.ErrNotFound)
	}
	if changed := kept.Changed(); changed != "" {
		t.Errorf("ORG-AC9 it changed\n%s", changed)
	}
	joined, err := w.JoinInvited(made.ID, mia.ID)
	if err != nil || joined.Organization != id || joined.UserID != mia.ID || joined.Role != service.Admin || !joined.Since.Equal(w.now) {
		t.Errorf("ORG-AC11 she joins as %+v, %v", joined, err)
	}
	same(t, "ORG-AC11 the people", w.people(id), "ada=owner mia=admin")
	_, err = w.JoinInvited(made.ID, mia.ID)
	is(t, "ORG-AC11 once more", err, service.ErrNotFound)
	_, err = w.Join(raw, mia.ID)
	is(t, "ORG-AC11 and by the link", err, service.ErrNotFound)
}

func TestWhoeverSaysNoIsNotAskedAgain(t *testing.T) { // ORG-AC11
	t.Parallel()
	w := newWorld(t)
	ada, mia := w.account("ada"), w.account("mia")
	id := w.organization("Boxworks", ada)
	raw, made, err := w.CreateInvite(w.asked(id, ada, "mia@x.example", service.Member))
	w.must(err)
	w.invites(id, ada, "other@x.example", service.Member)
	is(t, "ORG-AC11 she says no", w.DeclineInvite(made.ID, mia.ID), nil)
	is(t, "ORG-AC11 and again", w.DeclineInvite(made.ID, mia.ID), service.ErrNotFound)
	_, err = w.LookAtInvite(raw)
	is(t, "ORG-AC11 the link after that", err, service.ErrNotFound)
	_, err = w.Join(raw, mia.ID)
	is(t, "ORG-AC11 joining by it", err, service.ErrNotFound)
	same(t, "ORG-AC11 those that wait", w.waiting(id), []string{"other@x.example"})
	same(t, "ORG-AC11 the people", w.people(id), "ada=owner")
	w.joins(id, ada, mia, service.Member) // asked anew, she can say yes
	_, over, err := w.CreateInvite(w.asked(id, ada, "eve@x.example", service.Member))
	w.must(err)
	eve := w.account("eve")
	w.now = over.Until
	is(t, "ORG-AC11 no to one whose time is over", w.DeclineInvite(over.ID, eve.ID), service.ErrNotFound)
}

// TestAnInviteToAMemberEndsAsItIsUsed: an address can become a member's after the invite went to it.
func TestAnInviteToAMemberEndsAsItIsUsed(t *testing.T) { // ORG-AC11
	t.Parallel()
	for how, joins := range waysToJoin {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			ada, mia := w.account("ada"), w.account("mia")
			id := w.organization("Boxworks", ada)
			w.joins(id, ada, mia, service.Member)
			raw, made, err := w.CreateInvite(w.asked(id, ada, "mia.new@x.example", service.Admin))
			w.must(err)
			w.emailBecomes(mia, "mia.new@x.example")
			_, err = joins(w.Main, raw, made.ID, mia.ID)
			is(t, "ORG-AC11 joining what she is in", err, service.ErrAlreadyMember)
			same(t, "ORG-AC11 she is what she was", role(w, id, mia.ID), service.Member)
			same(t, "ORG-AC11 the invites that wait", w.waiting(id), []string{})
			_, err = w.LookAtInvite(raw)
			is(t, "ORG-AC11 the link", err, service.ErrNotFound)
		})
	}
}

func TestSomebodyNewJoinsWithTheirFirstPassword(t *testing.T) { // ORG-AC11, ORG-AC5
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Boxworks", ada)
	raw := w.invites(id, ada, "New.Person@x.example", service.Admin)
	kept := dbfail.Keep(t, w.DB())
	refused := func(what string, err, want error) {
		t.Helper()
		if want != nil {
			is(t, "ORG-AC11 "+what, err, want)
		} else if err == nil {
			t.Errorf("ORG-AC11 %s is taken", what)
		}
		if changed := kept.Changed(); changed != "" {
			t.Errorf("ORG-AC11 %s changed\n%s", what, changed)
		}
	}
	refused("no terms", third(w.JoinAnew(raw, hers, " ")), service.ErrNoTerms)
	refused("no password", third(w.JoinAnew(raw, "", "2027-04")), nil)
	refused("a password that is too short", third(w.JoinAnew(raw, "short", "2027-04")), nil)
	refused("a link that never was", third(w.JoinAnew("nothing", hers, "2027-04")), service.ErrNotFound)

	u, joined, err := w.JoinAnew(raw, hers, "2027-04")
	w.must(err)
	if u.ID == "" || u.Username != "New.Person@x.example" || joined.UserID != u.ID || joined.Organization != id || joined.Role != service.Admin {
		t.Errorf("ORG-AC11 they join as %+v, %+v", u, joined)
	}
	same(t, "ORG-AC11 the people", w.people(id), "New.Person=admin ada=owner")
	same(t, "ORG-AC11 the invites that wait", w.waiting(id), []string{})
	same(t, "ORG-AC11 they sign in", w.tries("new.person@x.example", hers), "in")
	terms, err := w.AcceptedTerms(u.ID)
	if err != nil || terms.Version != "2027-04" || !terms.At.Equal(w.now) {
		t.Errorf("ORG-AC5 they accepted %+v, %v", terms, err)
	}
	last, err := w.LastUsed(u.ID)
	if err != nil || last != id {
		t.Errorf("ORG-R2 they are led to %q, %v; want %q", last, err, id)
	}
	is(t, "ORG-AC11 the same link again", third(w.JoinAnew(raw, theirs, "2027-04")), service.ErrNotFound)
	same(t, "ORG-AC11 the password after that", w.tries("new.person@x.example", hers), "in")
	w.organization("Their own", u) // which they may have beside it
}

// TestTheAccountThatWaitsMakesRoomForTheInvited: somebody else can have signed up with the
// address before, and nothing of theirs is left.
func TestTheAccountThatWaitsMakesRoomForTheInvited(t *testing.T) { // ORG-AC2, ORG-AC11
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Boxworks", ada)
	stranger, link := w.waits("Mia@x.example", theirs, day)
	raw := w.invites(id, ada, "mia@x.example", service.Member)
	u, _, err := w.JoinAnew(raw, hers, "2027-04")
	w.must(err)
	if u.ID == stranger.ID {
		t.Error("ORG-AC2 it is the account of whoever signed up before")
	}
	same(t, "ORG-AC2 the password of a stranger", w.tries("mia@x.example", theirs), "wrong")
	same(t, "ORG-AC11 her own", w.tries("mia@x.example", hers), "in")
	_, err = w.Verify(link)
	is(t, "ORG-AC2 the link of a stranger", err, service.ErrNotFound)
	if got := w.accounts(); len(got) != 2 {
		t.Errorf("ORG-AC2 the accounts are %q", got)
	}
}

func TestAnAccountThatIsThereKeepsItsPassword(t *testing.T) { // ORG-AC11, ORG-AC2
	t.Parallel()
	w := newWorld(t)
	ada, mia := w.account("ada"), w.account("mia")
	id := w.organization("Boxworks", ada)
	raw := w.invites(id, ada, "MIA@x.example", service.Member)
	kept := dbfail.Keep(t, w.DB())
	is(t, "ORG-AC11 a new password by an invite", third(w.JoinAnew(raw, theirs, "2027-04")), service.ErrEmailTaken)
	if changed := kept.Changed(); changed != "" {
		t.Errorf("ORG-AC11 it changed\n%s", changed)
	}
	same(t, "ORG-AC11 her password", w.tries("mia@x.example", passphrase), "in")
	joined, err := w.Join(raw, mia.ID)
	if err != nil || joined.Organization != id {
		t.Errorf("ORG-AC11 she joins with her own: %+v, %v", joined, err)
	}
}

// TestOneInviteAtTheSameMoment is two tabs, two devices, or whoever takes it back just then.
func TestOneInviteAtTheSameMoment(t *testing.T) { // ORG-AC11
	t.Parallel()
	type do = func(m *service.Main, raw, id string, ada, mia access.User, org string) error
	join := func(m *service.Main, raw, _ string, _, mia access.User, _ string) error {
		return second(m.Join(raw, mia.ID))
	}
	byID := func(m *service.Main, _, id string, _, mia access.User, _ string) error {
		return second(m.JoinInvited(id, mia.ID))
	}
	decline := func(m *service.Main, _, id string, _, mia access.User, _ string) error {
		return m.DeclineInvite(id, mia.ID)
	}
	takeBack := func(m *service.Main, _, id string, ada, _ access.User, org string) error {
		taken, err := m.TakeBackInvite(org, id, ada.ID)
		if err == nil && !taken {
			return service.ErrNotFound
		}
		return err
	}
	for what, tc := range map[string]struct {
		two   [2]do
		joins [2]bool // which of them makes her a member
	}{
		"joined twice by the link":        {[2]do{join, join}, [2]bool{true, true}},
		"joined by the link and the menu": {[2]do{join, byID}, [2]bool{true, true}},
		"joined and said no to":           {[2]do{join, decline}, [2]bool{true, false}},
		"joined and taken back":           {[2]do{join, takeBack}, [2]bool{true, false}},
		"joined by the menu, taken back":  {[2]do{byID, takeBack}, [2]bool{true, false}},
		"said no to and taken back":       {[2]do{decline, takeBack}, [2]bool{}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			for range 5 {
				w := newWorld(t)
				ada, mia := w.account("ada"), w.account("mia")
				org := w.organization("Boxworks", ada)
				raw, made, err := w.CreateInvite(w.asked(org, ada, "mia@x.example", service.Member))
				w.must(err)
				at := func(do do) func(m *service.Main) error {
					return func(m *service.Main) error { return do(m, raw, made.ID, ada, mia, org) }
				}
				got := w.atOnce(at(tc.two[0]), at(tc.two[1]))
				oneOf(t, "ORG-AC11 "+what, got, service.ErrNotFound)
				want := service.Role("")
				for i, err := range got {
					if err == nil && tc.joins[i] {
						want = service.Member
					}
				}
				if now := role(w, org, mia.ID); now != want {
					t.Errorf("ORG-AC11 %s: they answer %v, and she is %q, want %q", what, got, now, want)
				}
				same(t, "ORG-AC11 "+what+", the invites that wait", w.waiting(org), []string{})
			}
		})
	}
}

// TestSomebodyNewAtTheSameMoment: the same page sent twice, and a sign-up by somebody else.
func TestSomebodyNewAtTheSameMoment(t *testing.T) { // ORG-AC11, ORG-AC2
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Boxworks", ada)
	raw := w.invites(id, ada, "mia@x.example", service.Member)
	anew := func(m *service.Main) error { return third(m.JoinAnew(raw, hers, "2027-04")) }
	oneOf(t, "ORG-AC11 the page sent twice", w.atOnce(anew, anew), service.ErrNotFound)
	same(t, "ORG-AC11 the people", w.people(id), "ada=owner mia=member")
	same(t, "ORG-AC11 the accounts", w.accounts(), []string{"ada@x.example", "mia@x.example"})

	raw = w.invites(id, ada, "eve@x.example", service.Member)
	got := w.atOnce(
		func(m *service.Main) error { return third(m.JoinAnew(raw, hers, "2027-04")) },
		func(m *service.Main) error { return third(m.SignUp("eve@x.example", theirs, "2027-04", noon.Add(day))) })
	is(t, "ORG-AC11 whoever was invited joins", got[0], nil)
	if got[1] != nil && !errors.Is(got[1], service.ErrEmailTaken) {
		t.Errorf("ORG-AC2 whoever signs up is told %v", got[1])
	}
	same(t, "ORG-AC2 whose password it is", w.tries("eve@x.example", hers), "in")
	same(t, "ORG-AC2 and not", w.tries("eve@x.example", theirs), "wrong")
}

// TestAnInviteThatEndsWhileTheAccountIsMade: hashing the password takes a while, and so can the
// wait for the turn to write. Its time is asked again in the write itself.
func TestAnInviteThatEndsWhileTheAccountIsMade(t *testing.T) { // ORG-AC11
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Boxworks", ada)
	raw := w.invites(id, ada, "eve@x.example", service.Member)
	var late atomic.Bool
	before := w.now
	w.Now = func() time.Time {
		if late.Load() {
			return before.Add(7 * day)
		}
		return before
	}
	kept, q := dbfail.Keep(t, w.DB()), dbfail.Watch(t, w.DB())
	var err error
	asked := q.During(func(n int) bool {
		late.Store(n > 1) // the first is the look at the invite, which is before the password
		return false
	}, func() { err = third(w.JoinAnew(raw, hers, "2027-04")) })
	is(t, "ORG-AC11 she joins as its week is over", err, service.ErrNotFound)
	if asked < 2 {
		t.Fatalf("it asks %d times: the write is not reached", asked)
	}
	if changed := kept.Changed(); changed != "" {
		t.Errorf("ORG-AC11 the refusal left\n%s", changed)
	}
}
