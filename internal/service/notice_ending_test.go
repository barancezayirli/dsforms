package service_test

import (
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// An address outside of an organization ends the emails about its messages by itself (T45 of
// phase 4; after-a-submit.md R22 and AC47, design E40 and E41): what is kept of its link and of
// its no. The pages and the emails are in hosted_notify_end_test.go.

const (
	sales = "sales@lind.example"
	other = "other@lind.example"
)

// saysYes has an address asked, and say yes.
func (w *world) saysYes(id, address string) {
	w.t.Helper()
	asked, err := w.NewNoticeLink(id, address, w.now.Add(time.Hour), true, oneMore)
	w.must(err)
	w.must(third(w.SayYes(asked.Secret)))
}

// endsAt is the key of the link in the emails to an address.
func (w *world) endsAt(id, address string) string {
	w.t.Helper()
	key, err := w.NoticeEndKey(id, address)
	w.must(err)
	return key
}

// saysNo uses a link, which has to work.
func (w *world) saysNo(key string) {
	w.t.Helper()
	if end, err := w.SayNo(key); err != nil || !end.Ended || end.Own {
		w.t.Fatalf("ACT-R22 a no by the link gives %+v, %v, want that the emails ended", end, err)
	}
}

// hasSaid fails unless an address said no, or gets a message that comes now, as wanted.
func (w *world) hasSaid(when, id, address string, saidNo, gets bool) {
	w.t.Helper()
	a, err := w.NoticeAddress(id, address)
	w.must(err)
	if a.SaidNo != saidNo || a.Gets(w.now) != gets || saidNo && !a.Needs() {
		w.t.Errorf("ACT-R22 %s %s stands as %+v and gets what comes now: %v; want a no: %v, and that it gets it: %v", when, address, a, a.Gets(w.now), saidNo, gets)
	}
}

// ofLind is a service with an organization of ada, to which these addresses said yes.
func ofLind(t *testing.T, said ...string) (w *world, id string, ada access.User) {
	t.Helper()
	w = newWorld(t)
	ada = w.account("ada")
	id = w.organization("Acme", ada)
	for _, address := range said {
		w.saysYes(id, address)
	}
	return w, id, ada
}

func TestAnAddressHasOneLinkThatEndsItsEmails(t *testing.T) { // ACT-R22
	t.Parallel()
	w, id, ada := ofLind(t, sales, other)
	box := w.organization("Boxworks", w.account("ben"))
	w.saysYes(box, sales)

	// Of many emails at one moment, by several programs, each has the same one.
	keys := make([]string, 6)
	var asks []func(m *service.Main) error
	for n := range keys {
		asks = append(asks, func(m *service.Main) (err error) { keys[n], err = m.NoticeEndKey(id, sales); return err })
	}
	w.must(errors.Join(w.atOnce(asks...)...))
	keys = append(keys, w.endsAt(id, sales))
	if one := slices.Compact(slices.Clone(keys)); len(one) != 1 || !regexp.MustCompile(`^[A-Za-z0-9_-]{22,}$`).MatchString(one[0]) {
		t.Errorf("ACT-R22 the emails to one address have the keys %q, want one, of 16 random bytes at least", one)
	}
	if of := []string{keys[0], w.endsAt(id, other), w.endsAt(box, sales)}; of[0] == of[1] || of[0] == of[2] || of[1] == of[2] {
		t.Errorf("ACT-R22 two addresses, and one address in two organizations, have the keys %q, want one each", of)
	}
	if end, err := w.LookAtNoticeEnd(keys[0]); err != nil || end != (service.NoticeEnd{Organization: id, Email: sales}) {
		t.Errorf("ACT-R22 the link stands for %+v, %v", end, err)
	}
	w.hasSaid("after a look at its link", id, sales, false, true)

	// Whoever gets no emails by a yes of its own has no link.
	w.must(second(w.NewNoticeLink(id, "asked@lind.example", w.now.Add(time.Hour), false, oneMore)))
	w.saysYes(id, "former@lind.example")
	w.saysNo(w.endsAt(id, "former@lind.example"))
	for what, address := range map[string]string{"never asked": "never@lind.example", "asked, with no answer": "asked@lind.example",
		"that said no": "former@lind.example", "of a member": ada.Username, "that is empty": ""} {
		if key, err := w.NoticeEndKey(id, address); !errors.Is(err, service.ErrNotFound) || key != "" {
			t.Errorf("ACT-R22 an address %s has the key %q, %v; want none, and ErrNotFound", what, key, err)
		}
	}
	if key, err := w.NoticeEndKey("no-organization", sales); !errors.Is(err, service.ErrNotFound) || key != "" {
		t.Errorf("ACT-R22 in an organization that never was there is the key %q, %v", key, err)
	}
}

// TestAYesFromBeforeTheUpdateHasALink, and one that was only asked has said neither.
func TestAYesFromBeforeTheUpdateHasALink(t *testing.T) { // ACT-R22
	t.Parallel()
	w := ofPhase2(t)
	db, err := support.Open(filepath.Join(w.dir, "service.db"))
	w.must(err)
	for _, address := range []string{sales, other} {
		_, err = db.Exec("INSERT INTO notice_addresses (organization_id, email, said_yes) SELECT id, ?, '2027-03-14 11:00:00' FROM organizations WHERE name = 'on both'", address)
		w.must(err)
	}
	_, err = db.Exec("INSERT INTO notice_addresses (organization_id, email) SELECT id, 'asked@lind.example' FROM organizations WHERE name = 'on both'")
	w.must(errors.Join(err, db.Close()))
	w.Main = w.opened()
	id := w.named("on both")
	w.hasSaid("after the update", id, sales, false, true)
	w.hasSaid("after the update", id, "asked@lind.example", false, false)
	if a, b := w.endsAt(id, sales), w.endsAt(id, other); a == b || a == "" || b == "" {
		t.Errorf("ACT-R22 after the update the two addresses have the links %q and %q", a, b)
	}
	w.saysNo(w.endsAt(id, sales))
	w.must(w.Close())
	w.Main = w.opened()
	w.hasSaid("after the next start", id, sales, true, false)
	w.hasSaid("after the next start", id, other, false, true)
}

// TestANoEndsTheEmailsOfOneOrganization, for a message of whichever moment, and as often as the
// link is used.
func TestANoEndsTheEmailsOfOneOrganization(t *testing.T) { // ACT-R22, ACT-AC47, E41, ORG-AC36
	t.Parallel()
	w, id, _ := ofLind(t, sales, other)
	box := w.organization("Boxworks", w.account("ben"))
	w.saysYes(box, sales)
	key, yes := w.endsAt(id, sales), w.now
	w.now = w.now.Add(time.Hour)
	want := service.NoticeEnd{Organization: id, Email: sales, Ended: true}
	for _, time := range []string{"the first", "the second"} {
		if end, err := w.SayNo(key); err != nil || end != want {
			t.Errorf("ACT-R22 %s no gives %+v, %v, want %+v", time, end, err, want)
		}
		if end, err := w.LookAtNoticeEnd(key); err != nil || end != want {
			t.Errorf("ACT-R22 after %s no the link stands for %+v, %v, want %+v", time, end, err, want)
		}
	}
	a, err := w.NoticeAddress(id, sales)
	w.must(err)
	for what, came := range map[string]time.Time{"before the yes": yes.Add(-time.Hour), "after the yes": yes.Add(time.Minute), "with the no": w.now, "after the no": w.now.Add(day)} {
		if a.Gets(came) {
			t.Errorf("ACT-R22 after a no the address gets a message that came %s", what)
		}
	}
	w.hasSaid("after the no", id, sales, true, false)
	w.hasSaid("after the no of another address", id, other, false, true)
	w.hasSaid("after a no in another organization", box, sales, false, true)
}

// TestAfterANoOnlyTheButtonAsks: saving a form asks for a link without the button (again is
// false), however long ago the no or the last link was.
func TestAfterANoOnlyTheButtonAsks(t *testing.T) { // ACT-R22, E41
	t.Parallel()
	w, id, _ := ofLind(t, sales)
	w.saysNo(w.endsAt(id, sales))
	taken := 0
	byItself := func(when string) {
		t.Helper()
		link, err := w.NewNoticeLink(id, sales, w.now.Add(time.Hour), false, func() (func(), bool) { taken++; return func() {}, true })
		if !errors.Is(err, service.ErrNoLinkDue) || link.Secret != "" || taken != 0 {
			t.Errorf("ACT-R22 %s a link goes by itself: %v, with %d emails taken; want that none is due", when, err, taken)
		}
	}
	byItself("at once")
	w.now = w.now.Add(400 * day)
	byItself("a year later")

	asked, err := w.NewNoticeLink(id, sales, w.now.Add(time.Hour), true, oneMore)
	w.must(err)
	w.must(asked.Sent())
	w.hasSaid("while a link is out", id, sales, true, false)
	w.now = w.now.Add(2 * time.Hour)
	byItself("once the link of the button is too old")
}

// TestAYesAfterANo: messages from then on, and none from between. The link in an old email ends
// them again.
func TestAYesAfterANo(t *testing.T) { // ACT-R22
	t.Parallel()
	w, id, _ := ofLind(t, sales)
	key := w.endsAt(id, sales)
	for round := range 2 {
		w.now = w.now.Add(time.Hour)
		w.saysNo(key)
		between := w.now.Add(time.Hour)
		w.now = w.now.Add(2 * time.Hour)
		w.saysYes(id, sales)
		w.hasSaid("after the new yes", id, sales, false, true)
		a, err := w.NoticeAddress(id, sales)
		w.must(err)
		if a.Gets(between) {
			t.Errorf("ACT-R22 in round %d the address gets a message from between its no and its yes", round+1)
		}
		if now := w.endsAt(id, sales); now != key {
			t.Errorf("ACT-R22 in round %d the emails after the new yes have the link %q, and the old ones %q", round+1, now, key)
		}
		if end, err := w.LookAtNoticeEnd(key); err != nil || end.Ended {
			t.Errorf("ACT-R22 in round %d the link in an old email stands for %+v, %v, want one that can end them", round+1, end, err)
		}
	}
	w.saysNo(key)
	w.hasSaid("by the link in an old email", id, sales, true, false)
}

// TestALinkOfNobodyEndsNothing: one that is wrong in whatever way is none, and neither of the two
// kinds of link does what the other does.
func TestALinkOfNobodyEndsNothing(t *testing.T) { // ACT-R22, E40
	t.Parallel()
	w, id, _ := ofLind(t, sales, other)
	key := w.endsAt(id, sales) // other has no link yet, as one from before the update
	used, err := w.NewNoticeLink(id, "used@lind.example", w.now.Add(time.Hour), false, oneMore)
	w.must(err)
	w.must(third(w.SayYes(used.Secret)))
	asks, err := w.NewNoticeLink(id, "asked@lind.example", w.now.Add(time.Hour), false, oneMore)
	w.must(err)
	kept := dbfail.Keep(t, w.DB())
	another := "A"
	if key[0] == 'A' {
		another = "B"
	}
	for what, raw := range map[string]string{
		"that is empty": "", "of spaces": "  ", "that never was": strings.Repeat("A", len(key)), "that is cut": key[:len(key)-1], "with one letter more": key + "A",
		"with a space": key + " ", "with one letter changed": another + key[1:], "in other capitals": swapped(key), "with a sign that means any": strings.Repeat("%", 3),
		"that asks for a yes": asks.Secret, "that asked for the yes": used.Secret, "that is the hash of one": access.LinkHash(key), "that is an address": sales,
	} {
		if end, err := w.LookAtNoticeEnd(raw); !errors.Is(err, service.ErrNotFound) || end != (service.NoticeEnd{}) {
			t.Errorf("ACT-R22 a look at a link %s gives %+v, %v, want ErrNotFound alone", what, end, err)
		}
		if end, err := w.SayNo(raw); !errors.Is(err, service.ErrNotFound) || end != (service.NoticeEnd{}) {
			t.Errorf("ACT-R22 a no by a link %s gives %+v, %v, want ErrNotFound alone", what, end, err)
		}
		if changed := kept.Changed(); changed != "" {
			t.Errorf("ACT-R22 a link %s changed\n%s", what, changed)
			kept.Back()
		}
	}
	w.saysNo(key)
	_, err = w.LookAtNoticeLink(key)
	is(t, "ACT-R22 the link that ends the emails, looked at as one that asks", err, service.ErrNotFound)
	is(t, "ACT-R22 a yes by the link that ends the emails", third(w.SayYes(key)), service.ErrNotFound)
	w.hasSaid("after all of them", id, sales, true, false)
}

// swapped is a word with its small letters in capitals, and the other way round.
func swapped(s string) string {
	return strings.Map(func(r rune) rune {
		if up := strings.ToUpper(string(r)); up != string(r) {
			return rune(up[0])
		}
		return rune(strings.ToLower(string(r))[0])
	}, s)
}

// TestALinkThatIsOutEndsWithTheNo: the button sent one after a no. Neither another no nor a leaving
// member leaves it there, or a yes comes of it that is older than what ended it.
func TestALinkThatIsOutEndsWithTheNo(t *testing.T) { // ACT-R22, ORG-AC36
	t.Parallel()
	for what, ends := range map[string]func(w *world, id, key string, ada, mia access.User){
		"another no": func(w *world, _, key string, _, _ access.User) { w.saysNo(key) },
		"its member left": func(w *world, id, _ string, ada, mia access.User) {
			w.joins(id, ada, mia, service.Member)
			w.must(w.RemoveMember(id, mia.ID, mia.ID))
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w, id, ada := ofLind(t, "mia@x.example")
			mia := w.account("mia")
			key := w.endsAt(id, mia.Username)
			w.saysNo(key)
			asked, err := w.NewNoticeLink(id, mia.Username, w.now.Add(day), true, oneMore)
			w.must(err)
			w.must(asked.Sent())
			if a, err := w.NoticeAddress(id, mia.Username); err != nil || !a.LinkOut {
				t.Fatalf("no link is out: %+v, %v, so this tests nothing", a, err)
			}
			ends(w, id, key, ada, mia)
			if a, err := w.NoticeAddress(id, mia.Username); err != nil || a.LinkOut {
				t.Errorf("ACT-R22 after %s the address stands as %+v, %v, want no link out", what, a, err)
			}
			is(t, "ACT-R22 a yes by the link from before "+what, third(w.SayYes(asked.Secret)), service.ErrNotFound)
			w.hasSaid("after "+what, id, mia.Username, true, false)
		})
	}
}

// TestAMemberEndsNothingByAnOldLink: neither whoever joined with the address, nor a member who had
// it before. A no from before they joined is there again once they are out.
func TestAMemberEndsNothingByAnOldLink(t *testing.T) { // ACT-R22
	t.Parallel()
	w, id, ada := ofLind(t, "mia@x.example", "omar@x.example", "lea@x.example")
	mia, omar, lea := w.account("mia"), w.account("omar"), w.account("lea")
	keys := map[string]string{}
	for _, who := range []access.User{mia, omar, lea} {
		keys[who.Username] = w.endsAt(id, who.Username)
	}
	w.saysNo(keys[omar.Username])
	for _, who := range []access.User{mia, omar, lea} {
		w.joins(id, ada, who, service.Member)
	}
	w.must(w.moves(lea, "lea2"))
	kept := dbfail.Keep(t, w.DB())
	own := func(when, address string) {
		t.Helper()
		for how, ask := range map[string]func(string) (service.NoticeEnd, error){"a look at": w.LookAtNoticeEnd, "a no by": w.SayNo} {
			if end, err := ask(keys[address]); err != nil || !end.Own || end.Organization != id || end.Email != address {
				t.Errorf("ACT-R22 %s the link of a member, %s, gives %+v, %v, want that they belong to the organization", how, when, end, err)
			}
		}
		if changed := kept.Changed(); changed != "" {
			t.Errorf("ACT-R22 the link of a member, %s, changed\n%s", when, changed)
			kept.Back()
		}
		if a, err := w.NoticeAddress(id, address); err != nil || !a.Gets(w.now) {
			t.Errorf("ACT-R22 a member's address, %s, stands as %+v, %v, want that it gets the messages", when, a, err)
		}
	}
	own("who had said yes", mia.Username)
	own("who had said no", omar.Username)
	own("who has another address now", lea.Username)

	w.must(w.RemoveMember(id, omar.ID, omar.ID))
	w.hasSaid("once its member left", id, omar.Username, true, false)
}

// TestAllAddressesStandAsEachDoes: the one question for many addresses says of each what the question
// for that one says. One that it leaves out is one of which nothing is kept.
func TestAllAddressesStandAsEachDoes(t *testing.T) { // ACT-R22, ORG-AC36
	t.Parallel()
	// Who says yes or no here is asked before they join, so that a member has a row too.
	w, id, ada := ofLind(t, "yes@lind.example", "no@lind.example", "asked-again@lind.example", "mia@x.example", "omar@x.example", "lea@x.example", "gone@x.example", "asked-out@lind.example")
	for _, address := range []string{"no@lind.example", "asked-again@lind.example", "omar@x.example", "asked-out@lind.example"} {
		w.saysNo(w.endsAt(id, address))
	}
	asks := func(address string, life time.Duration) {
		t.Helper()
		link, err := w.NewNoticeLink(id, address, w.now.Add(life), true, oneMore)
		w.must(err)
		w.must(link.Sent())
	}
	for range 3 { // all that it is asked after a no (LCH-R19)
		asks("asked-out@lind.example", time.Hour)
		w.now = w.now.Add(day)
	}
	asks("expired@lind.example", time.Hour)
	w.now = w.now.Add(2 * time.Hour)
	asks("out@lind.example", time.Hour)
	asks("asked-again@lind.example", time.Hour)
	gone, mia, omar, lea := w.account("gone"), w.account("mia"), w.account("omar"), w.account("lea")
	w.joins(id, ada, gone, service.Member)
	w.must(w.RemoveMember(id, gone.ID, gone.ID))
	for _, who := range []access.User{mia, omar, lea} {
		w.joins(id, ada, who, service.Member)
	}
	w.must(w.moves(lea, "lea2"))
	elsewhere := w.organization("Elsewhere", w.account("ben"))
	w.saysYes(elsewhere, "never@lind.example")

	own := service.NoticeAddress{Own: true}
	for address, want := range map[string]struct {
		stands service.NoticeAddress // but when a yes was said
		yes    bool
	}{
		"yes@lind.example":         {yes: true},
		"no@lind.example":          {stands: service.NoticeAddress{SaidNo: true}},
		"asked-again@lind.example": {stands: service.NoticeAddress{SaidNo: true, LinkOut: true, AskAgain: w.now.Add(day)}},
		"asked-out@lind.example":   {stands: service.NoticeAddress{SaidNo: true, NeverAgain: true}},
		"out@lind.example":         {stands: service.NoticeAddress{LinkOut: true}},
		"expired@lind.example":     {},
		"never@lind.example":       {},
		"gone@x.example":           {},
		ada.Username:               {stands: own}, // of whom nothing is kept
		mia.Username:               {stands: own}, // who had said yes
		omar.Username:              {stands: own}, // who had said no
		lea.Username:               {stands: own}, // who has another address now
	} {
		one, err := w.NoticeAddress(id, address)
		w.must(err)
		but := one
		but.SaidYes, but.AskAgain = time.Time{}, but.AskAgain.UTC()
		if but != want.stands || one.SaidYes.IsZero() == want.yes {
			t.Fatalf("ACT-R22 %s stands as %+v, want %+v and a yes: %v", address, one, want.stands, want.yes)
		}
		all, err := w.NoticeAddresses(id, []string{"no@lind.example", address, "yes@lind.example", address})
		w.must(err)
		if got, in := all[address]; in && got != one {
			t.Errorf("ACT-R22 among others %s stands as %+v, and alone as %+v", address, got, one)
		} else if !in && one != (service.NoticeAddress{Own: one.Own}) {
			t.Errorf("ACT-R22 %s is left out among others, and alone it stands as %+v", address, one)
		}
		if !all["no@lind.example"].SaidNo || all["yes@lind.example"].SaidYes.IsZero() {
			t.Errorf("ACT-R22 beside %s the others stand as %+v", address, all)
		}
	}
	if all, err := w.NoticeAddresses(id, nil); err != nil || len(all) > 0 {
		t.Errorf("ACT-R22 of no address it says %+v, %v", all, err)
	}
}

// TestTheLinkOfAnOldEmailOutlivesItsMember: somebody who said yes joins, leaves and says yes again. What
// they said before ends as they leave, and the link in their first emails ends the new ones too.
func TestTheLinkOfAnOldEmailOutlivesItsMember(t *testing.T) { // ACT-R22, ORG-AC36, ORG-AC31
	t.Parallel()
	// As a database of before has it: what goes with a member was the whole row.
	before := func(w *world) {
		_, err := w.DB().Exec(`DROP TRIGGER members_gone; CREATE TRIGGER members_gone AFTER DELETE ON members BEGIN
			INSERT OR IGNORE INTO former_emails (organization_id, user_id, email) SELECT OLD.organization_id, id, username FROM users WHERE id = OLD.user_id;
			DELETE FROM notice_addresses WHERE organization_id = OLD.organization_id AND said_no IS NULL AND email IN
				(SELECT email FROM former_emails WHERE organization_id = OLD.organization_id AND user_id = OLD.user_id); END`)
		w.must(err)
		w.must(w.Close())
		w.Main = w.opened()
	}
	for what, starts := range map[string]func(w *world){"a new database": func(*world) {}, "one of before, after a start": before} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w, id, ada := ofLind(t, "mia@x.example")
			starts(w)
			mia := w.account("mia")
			old := w.endsAt(id, mia.Username)
			w.joins(id, ada, mia, service.Member)
			w.must(w.RemoveMember(id, mia.ID, mia.ID))

			// No yes is left for anything: neither an email, nor a form of a copy that is put back.
			w.hasSaid("once they left", id, mia.Username, false, false)
			p, err := w.BeginPutBack(id)
			w.must(err)
			if slices.Contains(p.Known, mia.Username) || !slices.Contains(p.Departed, mia.Username) {
				t.Errorf("ORG-AC31 of who left, a copy that is put back knows %q, and has as gone %q; want them gone and not known", p.Known, p.Departed)
			}
			p.Close()

			asked, err := w.NewNoticeLink(id, mia.Username, w.now.Add(time.Hour), false, oneMore) // as a save asks
			w.must(err)
			w.must(third(w.SayYes(asked.Secret)))
			w.hasSaid("after the new yes", id, mia.Username, false, true)
			if now := w.endsAt(id, mia.Username); now != old {
				t.Errorf("ACT-R22 after the new yes the emails have the link %q, and the first ones %q", now, old)
			}
			w.saysNo(old)
			w.hasSaid("by the link in an old email", id, mia.Username, true, false)
		})
	}
}

// TestTheLinkGoesWithAWholeAccount: whoever deleted their account has said nothing any more.
func TestTheLinkGoesWithAWholeAccount(t *testing.T) { // PAY-AC39, ACT-R22
	t.Parallel()
	for what, first := range map[string]func(w *world, id string, mia access.User){
		"in the organization": func(*world, string, access.User) {},
		"out of it by then":   func(w *world, id string, mia access.User) { w.must(w.RemoveMember(id, mia.ID, mia.ID)) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w, id, ada := ofLind(t, "mia@x.example")
			mia := w.account("mia")
			key := w.endsAt(id, mia.Username)
			w.joins(id, ada, mia, service.Member)
			first(w, id, mia)
			w.must(w.DeleteAccount(mia))
			_, err := w.LookAtNoticeEnd(key)
			is(t, "PAY-AC39 the link in an email from before", err, service.ErrNotFound)
			if in := dbfail.Holding(t, w.DB(), mia.Username); slices.Contains(in, "notice_addresses.email") {
				t.Error("PAY-AC39 the address is still among those that said yes or no")
			}
		})
	}
}

// TestANoIsNotLostBesideOthers: two presses, a look and an email that asks for the link come at the
// same moment, each from a program of its own.
func TestANoIsNotLostBesideOthers(t *testing.T) { // ACT-R22
	t.Parallel()
	for range 5 {
		w, id, _ := ofLind(t, sales, other)
		key := w.endsAt(id, sales)
		got := w.atOnce(
			func(m *service.Main) error { return second(m.SayNo(key)) },
			func(m *service.Main) error { return second(m.SayNo(key)) },
			func(m *service.Main) error { return second(m.LookAtNoticeEnd(key)) },
			func(m *service.Main) error { return second(m.NoticeEndKey(id, other)) },
			func(m *service.Main) error {
				if _, err := m.NoticeEndKey(id, sales); !errors.Is(err, service.ErrNotFound) {
					return err
				}
				return nil
			},
		)
		w.must(errors.Join(got...))
		w.hasSaid("after two at once", id, sales, true, false)
		w.hasSaid("beside them", id, other, false, true)
	}
}

// TestAnAddressThatSaidNoIsStillKnown when the organization is put back from a copy, so that the
// step keeps it and says so: also one that a member had who left, said yes and then no.
func TestAnAddressThatSaidNoIsStillKnown(t *testing.T) { // ACT-R22, ORG-AC31
	t.Parallel()
	w, id, ada := ofLind(t, sales)
	mia := w.account("mia")
	w.joins(id, ada, mia, service.Member)
	w.must(w.RemoveMember(id, mia.ID, mia.ID))
	w.saysYes(id, mia.Username)
	for _, address := range []string{sales, mia.Username} {
		w.saysNo(w.endsAt(id, address))
	}
	p, err := w.BeginPutBack(id)
	w.must(err)
	defer p.Close()
	for _, address := range []string{sales, mia.Username} {
		if !slices.Contains(p.Known, address) || slices.Contains(p.Departed, address) {
			t.Errorf("ACT-R22 of %s, which said no, a copy that is put back knows %q, and has as gone %q; want it known and not gone", address, p.Known, p.Departed)
		}
	}
}
