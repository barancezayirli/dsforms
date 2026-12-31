package hosted_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A deletion that whoever runs the service said yes to (T68 of phase 6), by a program that is stopped at it, and beside
// a Stripe or a mail server that is away. What is expected comes from LCH-R12 and LCH-R13, the design's E11 and E12, and
// PAY-R21 for all that goes with it. The page itself is in hosted_owner_delete_test.go. The drivers are in
// removing_test.go, suspended_deleting_test.go, look_stops_test.go and killed_test.go.

const (
	theyAsked = "You asked us to, by email."
	itIsDone  = "delete " + service.EndDone // in the log
)

// readMark stands for the reason that a yes has read, as the page sends it.
var readMark = service.Asked{Reason: theyAsked}.ReasonMark()

// theOwner is whoever runs the service, as the page has them.
func (f *folder) theOwner() service.By { return service.By{Person: f.ada} }

// asksToDelete has the agent ask for a deletion, and gives the id of the question.
func (f *folder) asksToDelete(what, about string) (id string) {
	f.t.Helper()
	f.by(func(m *service.Main) error {
		q, err := m.AskDeletion(what, about, theyAsked, service.By{Person: f.ada, Agent: "zz-agent"})
		id = q.ID
		return err
	})
	return id
}

// idOf is the account of somebody, "" once there is none.
func (f *folder) idOf(name string) (id string) {
	f.t.Helper()
	f.by(func(m *service.Main) error {
		who, err := m.GetUserByUsername(name + "@people.example")
		if errors.Is(err, service.ErrNotFound) {
			return nil
		}
		id = who.ID
		return err
	})
	return id
}

// loggedOf is what the log says was done to somebody or something, by its id.
func (f *folder) loggedOf(about string) (did []string) {
	f.t.Helper()
	did = strings.Fields(strings.ReplaceAll(f.list(-1, "SELECT replace(did || '_' || ended, ' ', '_') FROM service_log WHERE about = ? ORDER BY rowid", about), ",", " "))
	for i := range did {
		did[i] = strings.ReplaceAll(did[i], "_", " ")
	}
	return did
}

// ofDeletions are the emails that tell somebody of a deletion, as "zz-ada".
func (f *folder) ofDeletions() (all []string) {
	f.outside.mu.Lock()
	defer f.outside.mu.Unlock()
	for _, l := range f.letters {
		if strings.HasSuffix(l.subject, " is deleted") {
			who, _, _ := strings.Cut(l.to, "@")
			all = append(all, who)
		}
	}
	slices.Sort(all)
	return all
}

func times(all []string, one string) (n int) {
	for _, is := range all {
		if is == one {
			n++
		}
	}
	return n
}

// TestKilledAtEachStepOfADeletionThatWasAskedFor: the program that is started next has it whole, with its question still
// open, or goes on to the end of it. The log has the deletion once, and its subscription is ended without money.
func TestKilledAtEachStepOfADeletionThatWasAskedFor(t *testing.T) { // LCH-R12, LCH-R13, PAY-AC37, design E6, E11
	t.Parallel()
	for what, makes := range map[string]func(t testing.TB) *shop{
		"one that has cancelled": func(t testing.TB) *shop { return cancelled(t, 2) },
		"a suspended one":        func(t testing.TB) *shop { return suspendedOne(t) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			var questions sync.Map // by the folder of the shop
			of := func(f *folder) string { id, _ := questions.Load(f.dir); return id.(string) }
			killedAnywhere(t, func(t *testing.T) *shop {
				s := makes(t)
				s.tells = true
				questions.Store(s.dir, s.asksToDelete(service.AskOrganization, s.ids[0]))
				return s
			}, func(r *running) {
				_ = r.DeleteAsked(context.Background(), of(r.folder), readMark, r.theOwner())
				r.settled()
				r.LookAtStripe(context.Background())
				r.turn()
			}, func(t *testing.T, s *shop) {
				s.t = t
				there := false
				s.by(func(m *service.Main) error {
					_, err := m.Organization(s.ids[0])
					if there = err == nil; errors.Is(err, service.ErrNotFound) {
						return nil
					}
					return err
				})
				if n := times(s.loggedOf(s.ids[0]), itIsDone); (n == 1) == there || n > 1 {
					t.Errorf("LCH-R13 after the stop it is there: %v, and the log has %d deletions of it", there, n)
				}
				r := s.opens()
				if there {
					s.is("LCH-R12 with nothing deleted it holds", s.where(0), "h1 held, m1 in, m2 waits, s1 in")
					if told := s.ofDeletions(); len(told) > 0 {
						t.Errorf("LCH-R12 with nothing deleted these are told: %q", told)
					}
					s.must(r.DeleteAsked(context.Background(), of(s.folder), readMark, s.theOwner())) // pressed again
					r.settled()
				}
				s.sleeps(r)
				r.turn()
				r.nobodyFinds("after the stop", 0)
				s.is("LCH-R12 after the stop what it paid is", s.ofThem(0), "canceled")
				s.is("LCH-R12 E6 there are", s.moneyOf(0), "1 taken, 0 back")
				s.is("LCH-R12 the other one is", s.ofThem(1), "active")
				if n := times(s.loggedOf(s.ids[0]), itIsDone); n != 1 {
					t.Errorf("LCH-R13 the log has %d deletions of it, want one", n)
				}
				if told := s.ofDeletions(); len(told) == 0 {
					t.Error("LCH-R12 it is deleted, and its owner was never told")
				}
			})
		})
	}
}

// TestKilledAtEachStepOfTellingOfADeletion, of an organization and of an account: whatever is gone, its people are told of
// it once. Twice is right only where the program was killed between an email and the note of it.
func TestKilledAtEachStepOfTellingOfADeletion(t *testing.T) { // LCH-R12, design E12, email.service.deleted
	t.Parallel()
	for _, what := range []string{service.AskOrganization, service.AskAccount} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 2)
			f.tells = true
			f.joins(0, "zz-cleo", service.Member)
			about := map[string]string{service.AskOrganization: f.ids[0], service.AskAccount: f.idOf("zz-cleo")}[what]
			who := map[string]string{service.AskOrganization: "zz-ada", service.AskAccount: "zz-cleo"}[what]
			id := f.asksToDelete(what, about)
			is := func(f *folder) bool {
				if what == service.AskAccount {
					return f.idOf("zz-cleo") != ""
				}
				return f.list(-1, "SELECT id FROM organizations WHERE leaving_at IS NULL AND id = ?", about) != ""
			}
			emails := func(told []string) (n int) {
				for _, line := range told {
					if strings.Contains(line, who+"@people.example") && strings.HasSuffix(line, " is deleted") {
						n++
					}
				}
				return n
			}
			killedAtEach(t, f, func(r *running) {
				_ = r.DeleteAsked(context.Background(), id, readMark, r.theOwner())
				r.settled()
				r.LookAtChanges(context.Background())
				r.settled()
			}, func(t *testing.T, f *left) {
				had := emails(f.asTold())
				if there := is(f.folder); there && had > 0 {
					t.Fatal("LCH-R12 it is still there, and they were told that it is deleted")
				}
				r := f.starts(setup{})
				if is(f.folder) {
					f.must(r.DeleteAsked(context.Background(), id, readMark, f.theOwner()))
					r.settled()
				}
				for range 6 {
					f.later(f.now().Add(30 * time.Minute))
					r.turn()
				}
				r.round()
				if is(f.folder) {
					t.Error("LCH-R12 after the next start it is still there")
				}
				all := emails(f.asTold())
				if unsure := had == 1 && f.at-f.sent <= lost; all != 1 && !(unsure && all == 2) {
					t.Errorf("LCH-R12 %d emails of the deletion went out, want one", all)
				}
				if n := times(f.loggedOf(about), itIsDone); n != 1 {
					t.Errorf("LCH-R13 the log has %d deletions of it, want one", n)
				}
				r.stops()
			})
		})
	}
}

// TestStripeIsAwayAsWhatWasAskedForIsDeleted: the organization that is suspended is gone at once, and what it pays is
// ended when Stripe is back.
func TestStripeIsAwayAsWhatWasAskedForIsDeleted(t *testing.T) { // LCH-R12, PAY-AC37, design E6
	t.Parallel()
	s := suspendedOne(t)
	id := s.asksToDelete(service.AskOrganization, s.ids[0])
	r := s.opens()
	r.turn()
	mended := s.stripe.Breaks("* *", stripetest.Away)
	s.must(r.DeleteAsked(context.Background(), id, readMark, s.theOwner()))
	r.settled()
	r.nobodyFinds("deleted with Stripe away", 0)
	s.sleeps(r)
	mended()
	s.hears(r)
	s.sleeps(r)
	s.endedForGood(r, "with Stripe back", 0, "1 taken, 0 back")
}

// TestTheEmailOfADeletionWaitsForTheMailServer, also over a stop, though nothing of the organization is left by then. Who
// is told is settled at the deletion.
func TestTheEmailOfADeletionWaitsForTheMailServer(t *testing.T) { // LCH-R12, design E12
	t.Parallel()
	f := newFolder(t, 2)
	f.tells = true
	for name, role := range map[string]service.Role{"zz-ben": service.Owner, "zz-cleo": service.Admin} {
		f.joins(0, name, role)
	}
	id := f.asksToDelete(service.AskOrganization, f.ids[0])
	r := f.starts(setup{})
	f.answers(func(string) error { return errors.New("the mail server is away") })
	f.must(r.DeleteAsked(context.Background(), id, readMark, f.theOwner()))
	r.settled()
	r.turn()
	r.nights(1)
	r.nobodyFinds("with no mail server", 0)
	r.stops()
	if told := f.ofDeletions(); len(told) != 0 {
		t.Fatalf("with no mail server these are told: %q", told)
	}
	f.answers(nil)
	r = f.starts(setup{})
	for range 6 {
		f.later(f.now().Add(30 * time.Minute))
		r.turn()
	}
	f.is("LCH-R12 with the mail server back", strings.Join(f.ofDeletions(), ", "), "zz-ada, zz-ben")
	for _, words := range []string{"zz-name 0 is deleted", theyAsked, "You did not ask for this? Answer this email."} {
		if all := f.lettersTo("zz-ben@people.example"); len(all) == 0 || !strings.Contains(all[len(all)-1], words) {
			t.Errorf("email.service.deleted it doesn't say %q: %q", words, all)
		}
	}
	r.stops()
}
