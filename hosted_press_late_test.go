package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"runtime/pprof"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Whoever presses a button of paying waits for the turn of the organization (T24 of phase 3). By
// the time they have it the organization may be deleted, or they may own it no more: the front
// door let them in before that. Each address of paying that is pressed is tried here, as the
// route table has it.

// latePress is a button of paying, in a state in which it does something.
type latePress struct {
	paid    []string // what Acme pays for, cancelled so that it can be deleted; nil for nothing
	presses func(c *counter, v *visitor) (path string, form url.Values)
	goesOn  bool // what is paid for isn't cancelled, so nobody can delete Acme meanwhile
	idle    bool // there is nothing left to do for it, however long it waited
	unpaid  bool // the month after is refused by the bank before the plan is cancelled
	leads   bool // it leads to a page of Stripe, to pay there, to give a card or to confirm
}

// latePresses has a line for each POST of paying and each thing that it can do. A task that adds a
// button (T25, T26, T27) adds its line here: what is paid by then, whatever else has to be so done
// at the beginning of presses, and what the page would send; until then the test below names it.
var latePresses = map[string]map[string]latePress{
	"POST /admin/plan/choose/{plan}": {
		"the first payment": {leads: true, presses: func(c *counter, v *visitor) (string, url.Values) { return c.ticks(v, c.opensPay(v, "small"), goOn) }},
		"a bigger plan": {paid: []string{"small"}, presses: func(c *counter, v *visitor) (string, url.Values) {
			o := c.offers(v, "big")
			return o.path, o.form
		}},
		"a bigger plan, and the bank asks": {paid: []string{"small"}, leads: true, presses: func(c *counter, v *visitor) (string, url.Values) {
			c.picks(stripetest.Asks)
			o := c.offers(v, "big")
			return o.path, o.form
		}},
		"a bigger plan that waits for the bank": {paid: []string{"small"}, leads: true, idle: true, goesOn: true, presses: func(c *counter, v *visitor) (string, url.Values) {
			c.picks(stripetest.Asks)
			o := c.offers(v, "big")
			c.owner().post(o.path, o.form)
			return o.path, o.form
		}},
		"a smaller plan": {paid: []string{"big"}, presses: func(c *counter, v *visitor) (string, url.Values) { return c.downOn(v, c.opensPay(v, "small")) }},
	},
	"POST /admin/plan/choose/{plan}/card": {
		"another card": {paid: []string{"small"}, leads: true, presses: func(c *counter, v *visitor) (string, url.Values) {
			return v.root + "/admin" + c.payFor("big") + "/card", nil
		}},
	},
	// A plan that goes on keeps Acme from being deleted. Of one that is cancelled the other owner's
	// page may still be open, with the button.
	"POST /admin/plan/cancel": {
		"to cancel":                    {paid: []string{"small"}, presses: byItself(cancelAt), goesOn: true},
		"to cancel, and it is already": {paid: []string{"small"}, presses: byItself(cancelAt), idle: true},
	},
	"POST /admin/plan/card": {
		"the card, on the page of payment": {paid: []string{"small"}, leads: true, presses: byItself(cardAt)},
	},
	"POST /admin/plan/receipts": {
		"to have the receipts": {paid: []string{"small"}, presses: byItself(receiptsAt)},
	},
	"POST /admin/plan/keep": {
		"to keep the plan":                         {paid: []string{"small"}, presses: byItself(keepAt)},
		"to keep the plan while a month is unpaid": {paid: []string{"small"}, unpaid: true, presses: byItself(keepAt)},
	},
	"POST /admin/plan/fix": {
		"to pay the month that is unpaid": {paid: []string{"small"}, unpaid: true, presses: byItself("/plan/fix")},
	},
	"POST /admin/plan/fix/card": {
		"another card for the month that is unpaid": {paid: []string{"small"}, unpaid: true, leads: true, presses: byItself("/plan/fix/card")},
	},
	"POST /admin/plan/extras/{extra}": {
		"the first payment of an extra": {paid: nil, leads: true, presses: func(c *counter, v *visitor) (string, url.Values) { return v.fills(c.opensExtra(v, "mail"), goOn, nil) }},
		"one more extra": {paid: []string{"small"}, goesOn: true, presses: func(c *counter, v *visitor) (string, url.Values) {
			o := c.offersExtra(v, "mail")
			return o.path, o.form
		}},
		"one more extra, and the bank asks": {paid: []string{"small"}, leads: true, goesOn: true, presses: func(c *counter, v *visitor) (string, url.Values) {
			c.picks(stripetest.Asks)
			o := c.offersExtra(v, "mail")
			return o.path, o.form
		}},
	},
	"POST /admin/plan/extras/{extra}/card": {
		"another card": {paid: []string{"small"}, leads: true, presses: func(c *counter, v *visitor) (string, url.Values) {
			return v.root + "/admin" + c.extraAt("mail") + "/card", nil
		}},
	},
	"POST /admin/plan/extras/{extra}/stop": {
		"to stop an extra": {paid: []string{"small", "mail"}, goesOn: true, presses: func(c *counter, v *visitor) (string, url.Values) {
			return c.saysYes(v, c.asksToStop(v, "Email"))
		}},
	},
	"POST /admin/plan/extras/{extra}/keep": {
		"to keep an extra": {paid: []string{"small", "mail"}, presses: func(c *counter, v *visitor) (string, url.Values) {
			return v.root + "/admin" + c.extraAt("mail") + "/keep", nil
		}},
	},
}

// byItself is a button that sends nothing beside its address.
func byItself(at string) func(*counter, *visitor) (string, url.Values) {
	return func(_ *counter, v *visitor) (string, url.Values) { return v.root + "/admin" + at, nil }
}

// firstAway is a Stripe that keeps whoever asks first waiting, in the turn, and has no answer then.
type firstAway struct {
	ofservice.Till
	armed       atomic.Bool
	asked, free chan struct{}
}

func (f *firstAway) is() bool {
	if !f.armed.CompareAndSwap(true, false) {
		return false
	}
	close(f.asked)
	<-f.free
	return true
}

func (f *firstAway) Subscriptions(ctx context.Context, customer, after string) ([]pay.Subscription, string, error) {
	if f.is() {
		return nil, "", pay.ErrAway
	}
	return f.Till.Subscriptions(ctx, customer, after)
}

func (f *firstAway) Checkout(ctx context.Context, key string, order pay.Order) (pay.Page, error) {
	if f.is() {
		return pay.Page{}, pay.ErrAway
	}
	return f.Till.Checkout(ctx, key, order)
}

// standsInTheTurn says whether what was begun with this label waits for the turn of an
// organization now: nothing else of the program tells of it.
func standsInTheTurn(label string) bool {
	var all bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&all, 1)
	return slices.ContainsFunc(strings.Split(all.String(), "\n\n"), func(one string) bool {
		return strings.Contains(one, fmt.Sprintf("%q", label)) && strings.Contains(one, ".turnIn+")
	})
}

// TestAPressThatWaitedIsAskedForAnew: once it has the turn it is answered as the front door answers
// the next one. Stripe is asked for nothing that takes money or changes something, nothing is
// written down, also not for later, and nobody has an email. Where nothing happens meanwhile the
// same press does what it is for, or none of that would say anything.
func TestAPressThatWaitedIsAskedForAnew(t *testing.T) { // PAY-AC11, PAY-AC37, PAY-R5, PAY-R21, design §3, E18
	t.Parallel()
	const deleted, nothing = "the organization is deleted", "nothing happens"
	meanwhile := map[string]func(c *counter) error{
		nothing:                      func(*counter) error { return nil },
		deleted:                      func(c *counter) error { return c.main.DeleteOrganization(c.acme, acmeName, c.ada.ID) },
		"she is taken out":           func(c *counter) error { return c.main.RemoveMember(c.acme, c.mia.ID, c.ada.ID) },
		"she is made a plain member": func(c *counter) error { c.becomes(c.mia, c.acme, roles.Member); return nil },
	}
	there := aCounter(t, aMarchDay).addressesOfPaying()
	for name := range there {
		if strings.HasPrefix(name, "POST ") && !strings.HasSuffix(name, "/*") && len(latePresses[name]) == 0 {
			t.Errorf("PAY-AC37 nobody said how %s is pressed: add it to latePresses", name)
		}
	}
	for name, states := range latePresses {
		if _, is := there[name]; !is {
			t.Errorf("PAY-AC37 %s is not there", name)
		}
		for what, one := range states {
			for _, happens := range slices.Sorted(maps.Keys(meanwhile)) {
				if one.goesOn && happens == deleted {
					continue // held to be refused, where nothing else happens
				}
				t.Run(what+", and "+happens, func(t *testing.T) {
					t.Parallel()
					c := one.counter(t)
					first := &firstAway{asked: make(chan struct{}), free: make(chan struct{})}
					c.startsAgain(func(d *hostedDeps) {
						c.asBefore(d)
						first.Till, d.till = d.till, first
					})
					ada, mia := c.owner(), c.anotherOwner()
					path, form := one.presses(c, mia)
					begins := func() { _ = c.behind.Look(context.WithoutCancel(t.Context()), c.acme) }
					if one.paid == nil { // then nothing is looked at, and another press has the turn
						to, sends := one.presses(c, ada)
						begins = func() { ada.post(to, sends) }
					}
					// What the plan changed is noted, and the next look at Stripe does what is noted: also the
					// one that a press has before it asks who is there. It is done by now, or it would look
					// as if the press had written it. A look that is under way still would leave a later note.
					c.settled()
					c.behind.LookAtChanges(t.Context())
					c.settled()
					if left, err := c.main.ToLookAt(); err != nil || len(left) > 0 {
						t.Fatalf("%d changes are still to be looked at (%v)", len(left), err)
					}
					first.armed.Store(true)
					over := make(chan struct{})
					go func() { defer close(over); begins() }()
					c.awaitsIt("the turn to be taken", first.asked)

					answers := make(chan answer, 1)
					go pprof.Do(context.Background(), pprof.Labels("press", t.Name()), func(context.Context) { answers <- mia.post(path, form) })
					support.Comes(t, "the press to stand in the turn, or to be answered", func() (any, bool) {
						return nil, len(answers) > 0 || standsInTheTurn(t.Name())
					})
					if len(answers) > 0 {
						t.Errorf("PAY-AC37 it takes no turn: it is answered while another one has it, %d", (<-answers).status)
						close(first.free)
						return
					}
					if one.goesOn && happens == nothing {
						if err := meanwhile[deleted](c); !errors.Is(err, service.ErrPaidFor) {
							t.Errorf("PAY-AC37 with a plan that goes on, deleting answers %v: take goesOn off this line", err)
						}
					}
					c.must(meanwhile[happens](c))
					main, writes, paid, letters := dbfail.Keep(t, c.main.DB()), c.writes(), c.paidAll(), len(c.letters.Got())
					close(first.free)
					c.awaitsIt("who had the turn", over)
					a := support.Within(t, support.Hangs, answers, "the answer to the press")
					c.settled()

					if happens == nothing {
						if n := c.writes() - writes; (n > 0) == one.idle || a.status != http.StatusSeeOther {
							t.Errorf("PAY-AC11 nothing happened meanwhile: it is answered %d, and Stripe is asked to change something %d times, with nothing to do %v: %.300s", a.status, n, one.idle, mainOf(a).words)
						}
						return
					}
					if changed := main.Changed(); changed != "" {
						t.Errorf("PAY-AC37 it writes down\n%s", changed)
					}
					c.passes(time.Minute)
					c.behind.LookAtStripe(t.Context()) // which does what was left for later
					c.settled()
					if n := c.writes() - writes; n != 0 {
						t.Errorf("PAY-AC37 Stripe is asked to change something %d times", n)
					}
					c.is("PAY-AC37 paid is", c.paidAll(), paid)
					if all := c.letters.Got(); len(all) != letters {
						t.Errorf("PAY-AC37 %d emails go out, the last is %q", len(all)-letters, all[len(all)-1].Open(t).Subject)
					}
					next := mia.post(path, form)
					if a.status != next.status || a.to != next.to || mainOf(a).words != mainOf(next).words {
						t.Errorf("PAY-AC11 it is answered %d, to %q: %.300s\nand the next press %d, to %q: %.300s", a.status, a.to, mainOf(a).words, next.status, next.to, mainOf(next).words)
					}
					if happens == deleted && a.status != http.StatusNotFound {
						t.Errorf("PAY-AC37 of a deleted one it is answered %d, want 404", a.status)
					}
				})
			}
		}
	}
}

// counter is the service with Acme as the press needs it.
func (p latePress) counter(t *testing.T) *counter {
	t.Helper()
	if p.paid != nil {
		c := aPayerWithMail(t, midMarch(), p.paid...)
		if !p.goesOn && !p.unpaid {
			c.notes()
		}
		// The letter that fillTwo has left to go to its waitlist is none of a press.
		support.Comes(t, "the letter to the waitlist to be out", func() (any, bool) {
			used := 0 // in whichever month
			err := c.main.DB().QueryRow("SELECT COALESCE(SUM(emails), 0) FROM emails_used WHERE organization_id = ?", c.acme).Scan(&used)
			return fmt.Sprint(used, " used, ", len(c.letters.Got()), " out, ", err), used == 2 && len(c.letters.Got()) == 2
		})
		if p.unpaid { // cancelled once it has failed, or there is no next month
			c.paysNextWith(stripetest.Refused)
			c.turnsTo(utc(time.April, 1, 12, 0))
			if owed := c.owed(); len(owed) != 1 {
				t.Fatalf("open are %v, so this tests no month that is unpaid", owed)
			}
			c.notes()
			c.settled()
		}
		return c
	}
	letters := postbox.Open(t)
	c := aCounter(t, midMarch(), func(d *hostedDeps) { d.sendsTo(letters) })
	c.letters = letters
	return c
}

// slow is the counter of a press with a Stripe whose answers can be kept back.
func (p latePress) slow(t *testing.T) (c *counter, s *lateStripe, mia *visitor, path string, form url.Values) {
	t.Helper()
	c = p.counter(t)
	s = &lateStripe{RoundTripper: c.stripe.Transport(), asked: make(chan struct{}, 1), free: make(chan struct{})}
	c.startsAgain(func(d *hostedDeps) {
		c.asBefore(d)
		d.paidThrough(t, s)
	})
	c.takesOver()
	mia = c.anotherOwner()
	path, form = p.presses(c, mia)
	c.settled()
	return c, s, mia, path, form
}

// TestNobodyWhoIsOutIsLedToStripe: whoever is taken out, or is no owner any more, while the last answer
// of Stripe is awaited is answered as on their next press, and led to no page of Stripe: not to pay,
// not to the card, and not to the page of the bank. Every line of latePresses says whether it leads there.
func TestNobodyWhoIsOutIsLedToStripe(t *testing.T) { // PAY-AC11, PAY-R5, PAY-R11, design §3, E8, E18, T27 J3
	t.Parallel()
	becomes := func(is roles.Role) func(c *counter) error {
		return func(c *counter) error { c.becomes(c.mia, c.acme, is); return nil }
	}
	for name, states := range latePresses {
		for what, one := range states {
			t.Run(name+", "+what, func(t *testing.T) {
				t.Parallel()
				_, s, mia, path, form := one.slow(t)
				s.begins(0, false)
				a := mia.post(path, form)
				last := s.ends()
				if leads := strings.HasPrefix(a.to, "https://"); leads != one.leads {
					t.Fatalf("PAY-AC11 it leads to %q (%d), and latePresses says that it leads to Stripe: %v. %.300s", a.to, a.status, one.leads, mainOf(a).words)
				}
				if !one.leads {
					return
				}
				if last == 0 {
					t.Fatal("Stripe is asked nothing on the way there, so this tests nothing")
				}
				for happens, do := range map[string]func(c *counter) error{
					"she is taken out":           func(c *counter) error { return c.main.RemoveMember(c.acme, c.mia.ID, c.ada.ID) },
					"she is made a plain member": becomes(roles.Member),
					"she is made an admin":       becomes(roles.Admin),
				} {
					for ends, away := range map[string]bool{"Stripe answers": false, "Stripe has no answer": true} {
						t.Run(happens+", and "+ends, func(t *testing.T) {
							t.Parallel()
							c, s, mia, path, form := one.slow(t)
							s.begins(last, away)
							answers := make(chan answer, 1)
							go func() { answers <- mia.post(path, form) }()
							support.Comes(t, "the last question to Stripe", func() (any, bool) {
								return len(answers), len(s.asked) > 0 || len(answers) > 0
							})
							if len(answers) > 0 {
								t.Fatalf("it is answered before question %d to Stripe, so this tests nothing", last)
							}
							c.must(do(c))
							close(s.free)
							a := support.Within(t, support.Hangs, answers, "the answer to the press")
							next := mia.post(path, form)
							if a.status != next.status || a.to != next.to || mainOf(a).words != mainOf(next).words {
								t.Errorf("PAY-AC11 it is answered %d, to %q: %.300s\nand the next one %d, to %q: %.300s", a.status, a.to, mainOf(a).words, next.status, next.to, mainOf(next).words)
							}
							if strings.HasPrefix(next.to, "https://") {
								t.Errorf("PAY-AC11 %s is led to %q all the same afterwards", happens, next.to)
							}
						})
					}
				}
			})
		}
	}
}
